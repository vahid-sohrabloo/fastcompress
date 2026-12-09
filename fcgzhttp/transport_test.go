package fcgzhttp

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vahid-sohrabloo/fastcompress/gzip"
	"github.com/vahid-sohrabloo/fastcompress/zstd"
)

// roundTripFunc is a parent RoundTripper for tests that need no network.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func gzipBytes(t testing.TB, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func zstdBytes(t testing.TB, b []byte) []byte {
	t.Helper()
	e, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	return e.EncodeAll(b, nil)
}

// fixedResponse returns a parent that records each request's
// Accept-Encoding and answers with body and Content-Encoding enc.
func fixedResponse(enc string, body []byte, sent *[]string) http.RoundTripper {
	return roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if sent != nil {
			*sent = append(*sent, r.Header.Get("Accept-Encoding"))
		}
		h := http.Header{"Content-Length": {"123"}}
		if enc != "" {
			h.Set("Content-Encoding", enc)
		}
		return &http.Response{StatusCode: 200, Header: h, ContentLength: int64(len(body)),
			Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
	})
}

func readAll(t *testing.T, resp *http.Response) []byte {
	t.Helper()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	return b
}

// Against the middleware over a real connection: each enabled set of
// codings is asked for and decoded, and the caller's request is left alone.
func TestTransportRealServer(t *testing.T) {
	var gotAE []string
	var mu sync.Mutex
	srv := httptest.NewServer(Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotAE = append(gotAE, r.Header.Get("Accept-Encoding"))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/plain")
		w.Write(payload)
	})))
	defer srv.Close()

	for _, tc := range []struct {
		name    string
		opts    []TransportOption
		wantAE  string
		decoded bool
	}{
		{"default", nil, "zstd,gzip", true},
		{"gzip", []TransportOption{TransportEnableZstd(false)}, "gzip", true},
		{"zstd", []TransportOption{TransportEnableGzip(false)}, "zstd", true},
		{"none", []TransportOption{TransportEnableGzip(false), TransportEnableZstd(false)}, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gotAE = nil
			client := &http.Client{Transport: Transport(&http.Transport{DisableCompression: true}, tc.opts...)}
			req, _ := http.NewRequest("GET", srv.URL, nil)
			req.Header.Set("X-Mine", "1")
			for range 3 { // the second and third use pooled decoders
				resp, err := client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				if got := readAll(t, resp); !bytes.Equal(got, payload) {
					t.Fatalf("body: %d bytes, want the %d-byte payload", len(got), len(payload))
				}
				if resp.Uncompressed != tc.decoded {
					t.Errorf("Uncompressed = %v, want %v", resp.Uncompressed, tc.decoded)
				}
				if ce := resp.Header.Get("Content-Encoding"); ce != "" {
					t.Errorf("Content-Encoding %q left on the response", ce)
				}
				if tc.decoded && (resp.ContentLength != -1 || resp.Header.Get("Content-Length") != "") {
					t.Errorf("ContentLength %d, Content-Length %q", resp.ContentLength, resp.Header.Get("Content-Length"))
				}
				if resp.Request != req {
					t.Error("resp.Request is not the caller's request")
				}
			}
			if len(req.Header) != 1 || req.Header.Get("Accept-Encoding") != "" {
				t.Errorf("caller's header changed: %v", req.Header)
			}
			for _, ae := range gotAE {
				if ae != tc.wantAE {
					t.Errorf("server got Accept-Encoding %q, want %q", ae, tc.wantAE)
				}
			}
		})
	}
}

// A request that sets Accept-Encoding itself, a HEAD and a Range request
// are sent as they are, and their responses are not touched.
func TestTransportLeavesRequestAlone(t *testing.T) {
	gz := gzipBytes(t, payload)
	for _, tc := range []struct {
		name   string
		method string
		header http.Header
		wantAE string
	}{
		{"caller Accept-Encoding", "GET", http.Header{"Accept-Encoding": {"gzip"}}, "gzip"},
		{"HEAD", "HEAD", nil, ""},
		{"Range", "GET", http.Header{"Range": {"bytes=0-10"}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sent []string
			var gotReq *http.Request
			parent := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				gotReq = r
				return fixedResponse("gzip", gz, &sent).RoundTrip(r)
			})
			req, _ := http.NewRequest(tc.method, "http://example.com/", nil)
			if tc.header != nil {
				req.Header = tc.header
			}
			resp, err := Transport(parent).RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			if gotReq != req {
				t.Error("the parent got a copy, not the caller's request")
			}
			if sent[0] != tc.wantAE {
				t.Errorf("sent Accept-Encoding %q, want %q", sent[0], tc.wantAE)
			}
			if got := readAll(t, resp); !bytes.Equal(got, gz) || resp.Uncompressed ||
				resp.Header.Get("Content-Encoding") != "gzip" {
				t.Error("response was changed")
			}
		})
	}
}

// Only the codings that were asked for are decoded; a Content-Encoding
// matches without regard to case and surrounding space.
func TestTransportContentEncoding(t *testing.T) {
	gz, zs := gzipBytes(t, payload), zstdBytes(t, payload)
	for _, tc := range []struct {
		name    string
		opts    []TransportOption
		enc     string
		body    []byte
		decoded bool
	}{
		{"gzip", nil, "gzip", gz, true},
		{"GZIP spaced", nil, " GZip ", gz, true},
		{"zstd", nil, "zstd", zs, true},
		{"zstd not asked", []TransportOption{TransportEnableZstd(false)}, "zstd", zs, false},
		{"gzip not asked", []TransportOption{TransportEnableGzip(false)}, "gzip", gz, false},
		{"br", nil, "br", []byte("not brotli"), false},
		{"x-gzip", nil, "x-gzip", gz, false},
		{"none", nil, "", payload, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, _ := http.NewRequest("GET", "http://example.com/", nil)
			resp, err := Transport(fixedResponse(tc.enc, tc.body, nil), tc.opts...).RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			got := readAll(t, resp)
			want := tc.body
			if tc.decoded {
				want = payload
			}
			if !bytes.Equal(got, want) || resp.Uncompressed != tc.decoded {
				t.Fatalf("got %d bytes (Uncompressed %v), want %d (%v)", len(got), resp.Uncompressed, len(want), tc.decoded)
			}
			wantCE := tc.enc
			if tc.decoded {
				wantCE = ""
			}
			if resp.Header.Get("Content-Encoding") != wantCE {
				t.Errorf("Content-Encoding %q", resp.Header.Get("Content-Encoding"))
			}
		})
	}
}

// A request with a nil Header still gets Accept-Encoding.
func TestTransportNilHeader(t *testing.T) {
	var sent []string
	u, _ := url.Parse("http://example.com/")
	req := &http.Request{Method: "GET", URL: u}
	resp, err := Transport(fixedResponse("", payload, &sent)).RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, resp)
	if sent[0] != "zstd,gzip" || req.Header != nil {
		t.Errorf("sent %q, caller's header %v", sent[0], req.Header)
	}
}

// An empty body (as a 204 or 304 can have, with a Content-Encoding) reads
// as empty; a broken one gives an error that stays, and the body can still
// be closed.
func TestTransportBodyErrors(t *testing.T) {
	gz := gzipBytes(t, payload)
	for _, tc := range []struct {
		name    string
		enc     string
		body    []byte
		wantErr bool
	}{
		{"empty gzip", "gzip", nil, false},
		{"empty zstd", "zstd", nil, false},
		{"truncated gzip", "gzip", gz[:len(gz)/2], true},
		{"corrupt gzip", "gzip", append(append([]byte{}, gz[:20]...), bytes.Repeat([]byte{0xff}, 100)...), true},
		{"bad gzip header", "gzip", []byte("plain text, not gzip"), true},
		{"bad zstd", "zstd", []byte("plain text, not zstd"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, _ := http.NewRequest("GET", "http://example.com/", nil)
			resp, err := Transport(fixedResponse(tc.enc, tc.body, nil)).RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			_, err = io.ReadAll(resp.Body)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ReadAll error %v, want error: %v", err, tc.wantErr)
			}
			if tc.wantErr {
				if _, err2 := resp.Body.Read(make([]byte, 10)); err2 != err {
					t.Errorf("second Read error %v, want the sticky %v", err2, err)
				}
			}
			if err := resp.Body.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := resp.Body.Read(make([]byte, 10)); err != http.ErrBodyReadAfterClose {
				t.Errorf("Read after Close: %v", err)
			}
		})
	}
}

// Close may run during a Read (net/http allows it, for example to cancel a
// download); the Read returns and the decoder is released once. Run with
// -race.
func TestTransportCloseDuringRead(t *testing.T) {
	for _, enc := range []string{"gzip", "zstd"} {
		t.Run(enc, func(t *testing.T) {
			full := gzipBytes(t, payload)
			if enc == "zstd" {
				full = zstdBytes(t, payload)
			}
			pr, pw := io.Pipe()
			sent := full[:len(full)-8]
			blocked := make(chan struct{})
			body := &signalReader{PipeReader: pr, want: len(sent), blocked: blocked}
			parent := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Encoding": {enc}},
					Body: body, Request: r}, nil
			})
			req, _ := http.NewRequest("GET", "http://example.com/", nil)
			resp, err := Transport(parent).RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			// Send all but the last 8 bytes (the gzip trailer, or the end of
			// the zstd frame), so that the decoder has started, every block
			// can be decoded, and a Read past the data blocks on the pipe.
			go pw.Write(sent)
			buf := make([]byte, 1<<10)
			if _, err := io.ReadFull(resp.Body, buf); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				_, err := io.Copy(io.Discard, resp.Body)
				done <- err
			}()
			select {
			case <-blocked: // a body Read is in progress, waiting for input
			case <-time.After(5 * time.Second):
				t.Fatal("no Read reached the end of the data sent")
			}
			resp.Body.Close() // closes pr: the blocked Read fails
			select {
			case err := <-done:
				if err == nil {
					t.Error("Read after Close returned no error")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("Read did not return after Close")
			}
			if _, err := resp.Body.Read(buf); !errors.Is(err, http.ErrBodyReadAfterClose) {
				t.Errorf("Read after Close: %v", err)
			}
		})
	}
}

// signalReader is a pipe's read side that closes blocked at the first
// Read made after want bytes (everything that will be written) have been
// read, so that this Read waits for input. Only the body's reader calls
// Read, one call at a time, so got needs no lock.
type signalReader struct {
	*io.PipeReader
	want, got int
	blocked   chan struct{}
	once      sync.Once
}

func (s *signalReader) Read(p []byte) (int, error) {
	if s.got >= s.want {
		s.once.Do(func() { close(s.blocked) })
	}
	n, err := s.PipeReader.Read(p)
	s.got += n
	return n, err
}

// A writable body (101 Switching Protocols) is returned as it is, even
// with a Content-Encoding the transport asked for.
func TestTransportWritableBody(t *testing.T) {
	type rwc struct {
		io.Reader
		io.Writer
		io.Closer
	}
	gz := gzipBytes(t, payload)
	body := rwc{bytes.NewReader(gz), io.Discard, io.NopCloser(nil)}
	parent := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusSwitchingProtocols,
			Header: http.Header{"Content-Encoding": {"gzip"}, "Upgrade": {"websocket"}},
			Body:   body, Request: r}, nil
	})
	req, _ := http.NewRequest("GET", "http://example.com/", nil)
	resp, err := Transport(parent).RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := resp.Body.(io.Writer); !ok || resp.Uncompressed || resp.Header.Get("Content-Encoding") != "gzip" {
		t.Error("a writable body was wrapped or its header changed")
	}
}

// Many bodies at once share the pools; each gets its own data. Run with
// -race.
func TestTransportConcurrent(t *testing.T) {
	bodies := make([][]byte, 8)
	encoded := make([][]byte, len(bodies))
	for i := range bodies {
		bodies[i] = []byte(strings.Repeat(string(rune('a'+i))+" some text ", 2000+i*500))
		if i%2 == 1 {
			encoded[i] = zstdBytes(t, bodies[i])
		} else {
			encoded[i] = gzipBytes(t, bodies[i])
		}
	}
	parent := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		i := int(r.URL.Path[1] - '0')
		enc := "gzip"
		if i%2 == 1 {
			enc = "zstd"
		}
		return fixedResponse(enc, encoded[i], nil).RoundTrip(r)
	})
	tr := Transport(parent)
	var wg sync.WaitGroup
	for g := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 20 {
				i := (g + j) % len(bodies)
				req, _ := http.NewRequest("GET", "http://example.com/"+string(rune('0'+i)), nil)
				resp, err := tr.RoundTrip(req)
				if err != nil {
					t.Error(err)
					return
				}
				got, err := io.ReadAll(resp.Body)
				resp.Body.Close()
				if err != nil || !bytes.Equal(got, bodies[i]) {
					t.Errorf("body %d: %d bytes, %v", i, len(got), err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

// An error of the parent comes back as it is.
func TestTransportParentError(t *testing.T) {
	want := errors.New("dial failed")
	parent := roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, want })
	req, _ := http.NewRequest("GET", "http://example.com/", nil)
	if _, err := Transport(parent).RoundTrip(req); err != want {
		t.Fatalf("error %v, want %v", err, want)
	}
}

// The gzhttp options: TransportAlwaysDecompress decodes responses the
// transport did not ask for, and a disabled coding; TransportCustomEval
// decides alone.
func TestTransportAlwaysAndCustomEval(t *testing.T) {
	gz := gzipBytes(t, payload)
	for _, tc := range []struct {
		name     string
		opts     []TransportOption
		callerAE string
		wantSent string
		decoded  bool
	}{
		{"always, caller AE", []TransportOption{TransportAlwaysDecompress(true)}, "gzip", "gzip", true},
		{"always, gzip disabled", []TransportOption{TransportAlwaysDecompress(true), TransportEnableGzip(false)}, "", "zstd", true},
		{"no always, gzip disabled", []TransportOption{TransportEnableGzip(false)}, "", "zstd", false},
		{"eval false", []TransportOption{TransportCustomEval(func(http.Header) bool { return false })}, "", "zstd,gzip", false},
		{"eval true, caller AE", []TransportOption{TransportCustomEval(func(h http.Header) bool {
			return h.Get("Content-Encoding") == "gzip"
		})}, "gzip", "gzip", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sent []string
			req, _ := http.NewRequest("GET", "http://example.com/", nil)
			if tc.callerAE != "" {
				req.Header.Set("Accept-Encoding", tc.callerAE)
			}
			resp, err := Transport(fixedResponse("gzip", gz, &sent), tc.opts...).RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			if sent[0] != tc.wantSent {
				t.Errorf("sent Accept-Encoding %q, want %q", sent[0], tc.wantSent)
			}
			got := readAll(t, resp)
			want := gz
			if tc.decoded {
				want = payload
			}
			if !bytes.Equal(got, want) || resp.Uncompressed != tc.decoded {
				t.Errorf("got %d bytes (Uncompressed %v), want %d (%v)", len(got), resp.Uncompressed, len(want), tc.decoded)
			}
		})
	}
}

// A response with stacked codings (two fields, or a list in one) is
// returned as it was sent: decoding only the gzip layer would leave a body
// still encoded but labelled as identity.
func TestTransportStackedCodings(t *testing.T) {
	gz := gzipBytes(t, payload)
	for _, ce := range [][]string{{"gzip", "br"}, {"gzip, br"}} {
		parent := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Encoding": ce},
				Body: io.NopCloser(bytes.NewReader(gz)), Request: r}, nil
		})
		req, _ := http.NewRequest("GET", "http://example.com/", nil)
		resp, err := Transport(parent).RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		if got := readAll(t, resp); !bytes.Equal(got, gz) || resp.Uncompressed ||
			len(resp.Header.Values("Content-Encoding")) != len(ce) {
			t.Errorf("%q: response was changed", ce)
		}
	}
}

// Reads after the end keep returning io.EOF.
func TestTransportReadAfterEOF(t *testing.T) {
	for _, enc := range []string{"gzip", "zstd"} {
		b := gzipBytes(t, payload)
		if enc == "zstd" {
			b = zstdBytes(t, payload)
		}
		req, _ := http.NewRequest("GET", "http://example.com/", nil)
		resp, err := Transport(fixedResponse(enc, b, nil)).RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := io.ReadAll(resp.Body); err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("%s: %d bytes, %v", enc, len(got), err)
		}
		for range 3 {
			if n, err := resp.Body.Read(make([]byte, 10)); n != 0 || err != io.EOF {
				t.Errorf("%s: Read after EOF = %d, %v", enc, n, err)
			}
		}
		resp.Body.Close()
	}
}

// A nil parent is http.DefaultTransport, and a response whose Request the
// parent set to something else keeps it.
func TestTransportParentDetails(t *testing.T) {
	if p := Transport(nil).(*transport).parent; p != http.DefaultTransport {
		t.Errorf("parent %v, want http.DefaultTransport", p)
	}
	other, _ := http.NewRequest("GET", "http://other.example/", nil)
	parent := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: http.NoBody, Request: other}, nil
	})
	req, _ := http.NewRequest("GET", "http://example.com/", nil)
	resp, err := Transport(parent).RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Request != other {
		t.Error("resp.Request was replaced")
	}
}

// The request copy does not let an append by the parent reach the
// caller's header arrays.
func TestTransportHeaderCopy(t *testing.T) {
	vals := make([]string, 1, 4)
	vals[0] = "a"
	req, _ := http.NewRequest("GET", "http://example.com/", nil)
	req.Header["X-List"] = vals
	parent := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		r.Header.Add("X-List", "b") // a misbehaving parent
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: http.NoBody, Request: r}, nil
	})
	if _, err := Transport(parent).RoundTrip(req); err != nil {
		t.Fatal(err)
	}
	if got := vals[:2][1]; got != "" {
		t.Errorf("caller's array was written: %q", got)
	}
}
