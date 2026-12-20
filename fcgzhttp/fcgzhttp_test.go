package fcgzhttp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/textproto"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vahid-sohrabloo/fastcompress/flate"
	"github.com/vahid-sohrabloo/fastcompress/gzip"
	"github.com/vahid-sohrabloo/fastcompress/zstd"
)

// payload is about 300 KB of text that compresses well, so every level
// finds matches and the stream spans several deflate and zstd blocks.
var payload = func() []byte {
	var b bytes.Buffer
	for i := 0; b.Len() < 300_000; i++ {
		fmt.Fprintf(&b, "line %d: the quick brown fox %d jumps over the lazy dog %x\n", i, i*7, i*i)
	}
	return b.Bytes()
}()

func decodeGzip(t *testing.T, b []byte) []byte {
	t.Helper()
	r, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func decodeZstd(t *testing.T, b []byte) []byte {
	t.Helper()
	d, err := zstd.NewReader(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	out, err := d.DecodeAll(b, nil)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// decode decodes body by its Content-Encoding.
func decode(t *testing.T, enc string, body []byte) []byte {
	t.Helper()
	switch enc {
	case "gzip":
		return decodeGzip(t, body)
	case "zstd":
		return decodeZstd(t, body)
	case "":
		return body
	}
	t.Fatalf("unexpected Content-Encoding %q", enc)
	return nil
}

// gzipRef is the middleware's default gzip output: a gzip.Writer at level
// with the incompressible-data shortcut SkipFast.
func gzipRef(t *testing.T, level int, data []byte) []byte {
	t.Helper()
	return gzipRefSkip(t, level, flate.SkipFast, data)
}

func gzipRefSkip(t *testing.T, level int, skip flate.SkipMode, data []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	gw, err := gzip.NewWriterLevel(&b, level)
	if err != nil {
		t.Fatal(err)
	}
	gw.SetSkipIncompressibleMode(skip)
	if _, err := gw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func zstdRef(t *testing.T, level, window int, data []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	opts := []zstd.EOption{zstd.WithEncoderZstdLevel(level), zstd.WithEncoderConcurrency(1)}
	if window != 0 {
		opts = append(opts, zstd.WithWindowSize(window))
	}
	e, err := zstd.NewWriter(&b, opts...)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func mustNew(t *testing.T, opts ...Option) func(http.Handler) http.Handler {
	t.Helper()
	wrap, err := New(opts...)
	if err != nil {
		t.Fatal(err)
	}
	return wrap
}

// do runs one request through h and returns the recorder.
func do(h http.Handler, method, acceptEncoding string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/", nil)
	if acceptEncoding != "" {
		req.Header.Set("Accept-Encoding", acceptEncoding)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func handlerOf(contentType string, body []byte) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		w.Write(body)
	})
}

var textHandler = handlerOf("text/plain", payload)

// Through the middleware, every level writes the bytes of a new writer at
// that level, though the middleware hands the body over in two parts.
func TestLevelsThroughHandler(t *testing.T) {
	for level := GzipMinLevel; level <= GzipMaxLevel; level++ {
		rec := do(mustNew(t, GzipLevel(level))(textHandler), "GET", "gzip")
		if enc := rec.Header().Get("Content-Encoding"); enc != "gzip" {
			t.Fatalf("gzip level %d: Content-Encoding %q", level, enc)
		}
		if !bytes.Equal(rec.Body.Bytes(), gzipRef(t, level, payload)) {
			t.Fatalf("gzip level %d: output differs from gzip.NewWriterLevel", level)
		}
	}
	for level := ZstdMinLevel; level <= ZstdMaxLevel; level++ {
		if testing.Short() && level > 9 && level != ZstdMaxLevel {
			continue
		}
		rec := do(mustNew(t, ZstdLevel(level))(textHandler), "GET", "zstd")
		if enc := rec.Header().Get("Content-Encoding"); enc != "zstd" {
			t.Fatalf("zstd level %d: Content-Encoding %q", level, enc)
		}
		if !bytes.Equal(rec.Body.Bytes(), zstdRef(t, level, 0, payload)) {
			t.Fatalf("zstd level %d: output differs from zstd.NewWriter", level)
		}
	}
}

// Many small writes decode to the same bytes.
func TestSmallWrites(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		for p := payload; len(p) > 0; {
			n := min(len(p), 100)
			w.Write(p[:n])
			p = p[n:]
		}
	})
	for _, ae := range []string{"gzip", "zstd"} {
		rec := do(Handler(h), "GET", ae)
		enc := rec.Header().Get("Content-Encoding")
		if enc != ae || !bytes.Equal(decode(t, enc, rec.Body.Bytes()), payload) {
			t.Fatalf("%s: Content-Encoding %q or body wrong", ae, enc)
		}
	}
}

// The pooled writers write the bytes of a new writer at the same level,
// also when they come back from the pool after an earlier stream.
func TestSameAsNewWriter(t *testing.T) {
	for level := GzipMinLevel; level <= GzipMaxLevel; level++ {
		want := gzipRef(t, level, payload)
		for round := range 3 {
			var got bytes.Buffer
			w := newGzipWriter(&got, level, flate.SkipFast)
			w.Write(payload)
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got.Bytes(), want) {
				t.Fatalf("gzip level %d round %d: output differs from gzip.NewWriterLevel", level, round)
			}
		}
	}
	for level := ZstdMinLevel; level <= ZstdMaxLevel; level++ {
		if testing.Short() && level > 9 && level != ZstdMaxLevel {
			continue
		}
		want := zstdRef(t, level, 0, payload)
		for round := range 3 {
			var got bytes.Buffer
			w := defaultZstd.get(&got, level)
			w.Write(payload)
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got.Bytes(), want) {
				t.Fatalf("zstd level %d round %d: output differs from zstd.NewWriter", level, round)
			}
		}
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

// A writer back in the pool after a failed or aborted stream still writes
// the bytes of a new one.
func TestReuseAfterErrorOrAbort(t *testing.T) {
	for range 3 {
		for _, e := range []encoder{newGzipWriter(failWriter{}, 6, flate.SkipFast), defaultZstd.get(failWriter{}, 3)} {
			e.Write(payload)
			e.Flush()
			e.Close()
		}
		for _, e := range []encoder{newGzipWriter(io.Discard, 6, flate.SkipFast), defaultZstd.get(io.Discard, 3)} {
			e.Write(payload[:len(payload)/2])
			e.abort()
		}
	}
	var got bytes.Buffer
	g := newGzipWriter(&got, 6, flate.SkipFast)
	g.Write(payload)
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), gzipRef(t, 6, payload)) {
		t.Fatal("gzip: output after a failed stream differs from a new writer's")
	}
	got.Reset()
	z := defaultZstd.get(&got, 3)
	z.Write(payload)
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), zstdRef(t, 3, 0, payload)) {
		t.Fatal("zstd: output after a failed stream differs from a new writer's")
	}
}

func TestUseAfterClose(t *testing.T) {
	for _, w := range []encoder{newGzipWriter(io.Discard, 1, flate.SkipFast), defaultZstd.get(io.Discard, 1)} {
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatalf("second Close: %v", err)
		}
		w.abort() // no-op after Close
		if _, err := w.Write([]byte("x")); err != errClosed {
			t.Fatalf("Write after Close: %v", err)
		}
		if err := w.Flush(); err != errClosed {
			t.Fatalf("Flush after Close: %v", err)
		}
	}
}

func TestNegotiate(t *testing.T) {
	both := &config{preferZstd: true}
	preferGzip := &config{}
	noZstd := &config{noZstd: true, preferZstd: true}
	noGzip := &config{noGzip: true, preferZstd: true}
	for _, tc := range []struct {
		cfg    *config
		header []string
		want   coding
	}{
		{both, nil, identity},
		{both, []string{""}, identity},
		{both, []string{"gzip"}, codingGzip},
		{both, []string{"zstd"}, codingZstd},
		{both, []string{"gzip, zstd"}, codingZstd},
		{preferGzip, []string{"gzip, zstd"}, codingGzip},
		{both, []string{"gzip;q=1, zstd;q=0.5"}, codingGzip},
		{both, []string{"gzip;q=0.5, zstd;q=0.9"}, codingZstd},
		{preferGzip, []string{"gzip;q=0.5, zstd;q=0.501"}, codingZstd},
		{both, []string{"GZIP", "Zstd;Q=0"}, codingGzip},             // case, two lines, q=0
		{both, []string{"  gzip ; q = 0.8 ,deflate,br"}, codingGzip}, // whitespace
		{both, []string{"gzip;q=0, zstd;q=0"}, identity},
		{both, []string{"gzip;q=0."}, identity}, // "0." is a valid zero
		{both, []string{"gzip;q=1.000"}, codingGzip},
		{both, []string{"gzip;q=1.5"}, identity},    // malformed: ignored
		{both, []string{"gzip;q=0.0001"}, identity}, // too many digits
		{both, []string{"gzip;q=abc, zstd"}, codingZstd},
		{both, []string{"gzip, gzip;q=0"}, codingGzip}, // first entry counts
		{both, []string{"x-gzip"}, codingGzip},
		{both, []string{"x-gzip, gzip;q=0"}, identity},
		{both, []string{"*"}, identity}, // "*" alone selects nothing
		{both, []string{"*;q=0, gzip"}, codingGzip},
		{both, []string{"br, deflate"}, identity},
		{both, []string{"gzip;q=0.5, identity"}, identity}, // identity wins on q
		{both, []string{"gzip;q=0.5, *"}, identity},        // "*" stands for identity
		{both, []string{"gzip, identity"}, codingGzip},     // a tie goes to the coding
		{both, []string{"gzip;q=0.5, identity;q=0"}, codingGzip},
		{both, []string{"gzip;q=0.5, *;q=1, identity;q=0.1"}, codingGzip},
		{noZstd, []string{"zstd"}, identity},
		{noZstd, []string{"gzip;q=0.1, zstd"}, codingGzip},
		{noGzip, []string{"gzip"}, identity},
		{noGzip, []string{"gzip, zstd;q=0.1"}, codingZstd},
	} {
		if got := tc.cfg.negotiate(tc.header); got != tc.want {
			t.Errorf("%q (prefer zstd %v, gzip off %v, zstd off %v): got %d, want %d", tc.header, tc.cfg.preferZstd, tc.cfg.noGzip, tc.cfg.noZstd, got, tc.want)
		}
	}
}

func TestVary(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(http.Header)
		ae   string
		want []string
	}{
		{"compressed", nil, "gzip", []string{"Accept-Encoding"}},
		{"no Accept-Encoding", nil, "", []string{"Accept-Encoding"}},
		{"identity only", nil, "identity", []string{"Accept-Encoding"}},
		{"handler replaced Vary", func(h http.Header) { h.Set("Vary", "Origin") }, "zstd", []string{"Origin", "Accept-Encoding"}},
		{"handler listed it", func(h http.Header) { h.Set("Vary", "Origin, accept-encoding") }, "zstd", []string{"Origin, accept-encoding"}},
		{"handler added it", func(h http.Header) { h.Add("Vary", "Accept-Encoding") }, "zstd", []string{"Accept-Encoding", "Accept-Encoding"}},
		{"star", func(h http.Header) { h.Set("Vary", "*") }, "gzip", []string{"*"}},
	} {
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if tc.set != nil {
				tc.set(w.Header())
			}
			w.Header().Set("Content-Type", "text/plain")
			w.Write(payload)
		})
		rec := do(Handler(h), "GET", tc.ae)
		if got := rec.Header().Values("Vary"); !equalStrings(got, tc.want) {
			t.Errorf("%s: Vary %q, want %q", tc.name, got, tc.want)
		}
	}
	// Vary is added once, also when the request is not wrapped.
	outer := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Accept-Encoding")
		Handler(textHandler).ServeHTTP(w, r)
	})
	for _, ae := range []string{"", "gzip"} {
		if got := do(outer, "GET", ae).Header().Values("Vary"); len(got) != 1 {
			t.Errorf("Accept-Encoding %q: Vary %q, want one Accept-Encoding", ae, got)
		}
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Responses that must go out as the handler wrote them.
func TestNotCompressed(t *testing.T) {
	big := payload[:4000]
	for _, tc := range []struct {
		name string
		h    http.HandlerFunc
		opts []Option
		etag string // the ETag expected, if the handler sets one
	}{
		{name: "Content-Encoding set", h: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Encoding", "br")
			w.Write(big)
		}},
		{name: "204", h: func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}},
		{name: "304", h: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Etag", `"v1"`)
			w.WriteHeader(http.StatusNotModified)
		}, etag: `"v1"`}, // no Content-Type: the 200 may not have been compressed
		{name: "206", h: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusPartialContent)
			w.Write(big)
		}},
		{name: "Content-Range", h: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Content-Range", "bytes 0-3999/300000")
			w.Write(big)
		}},
		{name: "short", h: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Content-Length", "1023")
			w.Header().Set("Etag", `"v1"`)
			w.Write(big[:1023])
		}, etag: `"v1"`},
		{name: "short without Content-Length", h: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Write(big[:500])
			w.Write(big[500:1000])
		}},
		{name: "short, MinSize 5000", h: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Write(big)
		}, opts: []Option{MinSize(5000)}},
		{name: "image/png", h: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			w.Write(big)
		}},
		{name: "VIDEO/mp4; params", h: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "VIDEO/mp4; codecs=avc1")
			w.Write(big)
		}},
		{name: "not in ContentTypes", h: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Write(big)
		}, opts: []Option{ContentTypes([]string{"text/*"})}},
		{name: "in ExceptContentTypes", h: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			w.Write(big)
		}, opts: []Option{ExceptContentTypes([]string{"text/csv"})}},
		{name: "empty Content-Type with an allow list", h: func(w http.ResponseWriter, r *http.Request) {
			w.Header()["Content-Type"] = nil
			w.Write(big)
		}, opts: []Option{ContentTypes([]string{"*/*"})}},
		{name: "sniffed image/png", h: func(w http.ResponseWriter, r *http.Request) {
			w.Write(append([]byte("\x89PNG\x0D\x0A\x1A\x0A"), big...))
		}},
	} {
		for _, ae := range []string{"gzip", "zstd"} {
			plain := httptest.NewRecorder()
			tc.h.ServeHTTP(plain, httptest.NewRequest("GET", "/", nil))
			rec := do(mustNew(t, tc.opts...)(tc.h), "GET", ae)
			if enc := rec.Header().Get("Content-Encoding"); enc != plain.Header().Get("Content-Encoding") {
				t.Errorf("%s, %s: Content-Encoding %q", tc.name, ae, enc)
			}
			if rec.Code != plain.Code || !bytes.Equal(rec.Body.Bytes(), plain.Body.Bytes()) {
				t.Errorf("%s, %s: status %d and %d bytes, want %d and %d", tc.name, ae, rec.Code, rec.Body.Len(), plain.Code, plain.Body.Len())
			}
			for _, k := range []string{"Content-Length", "Content-Type", "Content-Range"} {
				if got, want := rec.Header().Get(k), plain.Header().Get(k); got != want {
					t.Errorf("%s, %s: %s %q, want %q", tc.name, ae, k, got, want)
				}
			}
			if got := rec.Header().Get("Etag"); got != tc.etag {
				t.Errorf("%s, %s: ETag %q, want %q", tc.name, ae, got, tc.etag)
			}
		}
	}
}

// The header changes a compressed response gets.
func TestCompressedHeaders(t *testing.T) {
	for _, tc := range []struct{ etag, want string }{
		{`"v1"`, `W/"v1"`},
		{`W/"v1"`, `W/"v1"`},
		{"", ""},
	} {
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
			w.Header().Set("Accept-Ranges", "bytes")
			if tc.etag != "" {
				w.Header().Set("Etag", tc.etag)
			}
			w.Write(payload)
		})
		rec := do(Handler(h), "GET", "gzip")
		hdr := rec.Header()
		if hdr.Get("Content-Encoding") != "gzip" {
			t.Fatalf("Content-Encoding %q", hdr.Get("Content-Encoding"))
		}
		if _, ok := hdr["Content-Length"]; ok {
			t.Error("Content-Length kept")
		}
		if _, ok := hdr["Accept-Ranges"]; ok {
			t.Error("Accept-Ranges kept")
		}
		if got := hdr.Get("Etag"); got != tc.want {
			t.Errorf("ETag %q, want %q", got, tc.want)
		}
		if !bytes.Equal(decodeGzip(t, rec.Body.Bytes()), payload) {
			t.Error("body does not decode to the payload")
		}
	}
}

// Without a Content-Type, the type is sniffed and set as net/http would,
// for compressed and uncompressed responses.
func TestSniff(t *testing.T) {
	html := append([]byte("<!DOCTYPE html><html><body>"), payload...)
	for _, tc := range []struct {
		body    []byte
		enc     string
		wantCT  string
		comment string
	}{
		{payload, "zstd", "text/plain; charset=utf-8", "large text"},
		{html, "zstd", "text/html; charset=utf-8", "large html"},
		{payload[:100], "", "text/plain; charset=utf-8", "short text"},
		{payload[:700], "zstd", "text/plain; charset=utf-8", "MinSize 0, sniffed on 512 bytes"},
	} {
		opts := []Option{}
		if tc.comment == "MinSize 0, sniffed on 512 bytes" {
			opts = append(opts, MinSize(0))
		}
		rec := do(mustNew(t, opts...)(handlerOf("", tc.body)), "GET", "zstd")
		if got := rec.Header().Get("Content-Type"); got != tc.wantCT {
			t.Errorf("%s: Content-Type %q, want %q", tc.comment, got, tc.wantCT)
		}
		enc := rec.Header().Get("Content-Encoding")
		if enc != tc.enc {
			t.Errorf("%s: Content-Encoding %q, want %q", tc.comment, enc, tc.enc)
		}
		if !bytes.Equal(decode(t, enc, rec.Body.Bytes()), tc.body) {
			t.Errorf("%s: body differs", tc.comment)
		}
	}
	// Content-Length known and below the sniff length: decided on those bytes.
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "300")
		w.Write(payload[:300])
	})
	rec := do(mustNew(t, MinSize(100))(h), "GET", "gzip")
	if rec.Header().Get("Content-Encoding") != "gzip" || rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("Content-Length 300: header %v", rec.Header())
	}
}

func TestMinSize(t *testing.T) {
	wrap := mustNew(t, MinSize(0))
	rec := do(wrap(handlerOf("text/plain", []byte("hi"))), "GET", "gzip")
	if rec.Header().Get("Content-Encoding") != "gzip" || string(decodeGzip(t, rec.Body.Bytes())) != "hi" {
		t.Errorf("MinSize 0: 2-byte body not compressed")
	}
	rec = do(wrap(handlerOf("text/plain", nil)), "GET", "gzip")
	if rec.Header().Get("Content-Encoding") != "" || rec.Body.Len() != 0 {
		t.Errorf("MinSize 0: empty body compressed")
	}
	// Exactly MinSize bytes is compressed.
	rec = do(Handler(handlerOf("text/plain", payload[:1024])), "GET", "gzip")
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Errorf("1024 bytes not compressed")
	}
}

// HEAD gets the header fields of the GET, and no body.
func TestHead(t *testing.T) {
	serve := func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "a.txt", time.Unix(0, 0), bytes.NewReader(payload))
	}
	get := do(Handler(http.HandlerFunc(serve)), "GET", "zstd")
	head := do(Handler(http.HandlerFunc(serve)), "HEAD", "zstd")
	if head.Body.Len() != 0 {
		t.Errorf("HEAD body %d bytes", head.Body.Len())
	}
	for _, k := range []string{"Content-Encoding", "Content-Length", "Content-Type", "Vary", "Accept-Ranges"} {
		if g, h := get.Header().Get(k), head.Header().Get(k); g != h {
			t.Errorf("%s: GET %q, HEAD %q", k, g, h)
		}
	}
	if head.Header().Get("Content-Encoding") != "zstd" {
		t.Errorf("HEAD Content-Encoding %q", head.Header().Get("Content-Encoding"))
	}
	// A short response keeps its Content-Length.
	short := func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "a.txt", time.Unix(0, 0), bytes.NewReader(payload[:100]))
	}
	head = do(Handler(http.HandlerFunc(short)), "HEAD", "zstd")
	if head.Header().Get("Content-Length") != "100" || head.Header().Get("Content-Encoding") != "" {
		t.Errorf("short HEAD: header %v", head.Header())
	}
}

// http.ServeContent answers a Range request with 206 and uncompressed bytes;
// If-None-Match with the weak ETag of a compressed response gives a 304
// with that weak ETag.
func TestServeContent(t *testing.T) {
	h := Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Etag", `"abc"`)
		http.ServeContent(w, r, "a.txt", time.Unix(0, 0), bytes.NewReader(payload))
	}))
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("Range", "bytes=10-19")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusPartialContent || rec.Header().Get("Content-Encoding") != "" || !bytes.Equal(rec.Body.Bytes(), payload[10:20]) {
		t.Errorf("Range: status %d, Content-Encoding %q, body %q", rec.Code, rec.Header().Get("Content-Encoding"), rec.Body.Bytes())
	}

	// Revalidation on a real server: the client holding the gzip response
	// sends W/"abc" and gets a 304 with W/"abc"; one holding the
	// uncompressed response sends "abc" and gets "abc".
	srv, client := newServer(t, h)
	resp, _, err := get(t, client, srv.URL, "GET", "gzip")
	if err != nil {
		t.Fatal(err)
	}
	if etag := resp.Header.Get("Etag"); etag != `W/"abc"` {
		t.Fatalf("ETag %q", etag)
	}
	for _, tc := range []struct{ inm, want string }{
		{`W/"abc"`, `W/"abc"`},
		{`"x", W/"abc"`, `W/"abc"`},
		{`"abc"`, `"abc"`},
	} {
		req, _ := http.NewRequest("GET", srv.URL, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		req.Header.Set("If-None-Match", tc.inm)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotModified || resp.Header.Get("Etag") != tc.want {
			t.Errorf("If-None-Match %s: status %d, ETag %q, want %q", tc.inm, resp.StatusCode, resp.Header.Get("Etag"), tc.want)
		}
	}
}

// A Flush from the handler sends everything written so far: the bytes the
// client has at that point decode to what the handler wrote.
func TestFlush(t *testing.T) {
	for _, cut := range []int{10, len(payload) / 2} { // before and after MinSize
		for _, ae := range []string{"gzip", "zstd"} {
			rec := httptest.NewRecorder()
			var atFlush []byte
			var flushedHeader bool
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/plain")
				w.Write(payload[:cut])
				w.(http.Flusher).Flush()
				atFlush = append([]byte(nil), rec.Body.Bytes()...)
				flushedHeader = rec.Flushed && rec.Header().Get("Content-Encoding") == ae
				w.Write(payload[cut:])
			})
			req := httptest.NewRequest("GET", "/", nil)
			req.Header.Set("Accept-Encoding", ae)
			Handler(h).ServeHTTP(rec, req)
			if !flushedHeader {
				t.Fatalf("%s cut %d: header not flushed with Content-Encoding", ae, cut)
			}
			var partial []byte
			if ae == "gzip" {
				// A flushed gzip stream has no trailer yet: read what inflates.
				r, err := gzip.NewReader(bytes.NewReader(atFlush))
				if err != nil {
					t.Fatal(err)
				}
				partial, _ = io.ReadAll(r)
			} else {
				d, err := zstd.NewReader(bytes.NewReader(atFlush))
				if err != nil {
					t.Fatal(err)
				}
				partial, _ = io.ReadAll(d)
				d.Close()
			}
			if !bytes.Equal(partial, payload[:cut]) {
				t.Fatalf("%s cut %d: at Flush the client can decode %d bytes", ae, cut, len(partial))
			}
			if !bytes.Equal(decode(t, ae, rec.Body.Bytes()), payload) {
				t.Fatalf("%s cut %d: decoded body differs from the payload", ae, cut)
			}
		}
	}
}

// A streaming handler that flushes before writing (server-sent events) gets
// its header out at once; an empty stream is still a valid one.
func TestFlushBeforeWrite(t *testing.T) {
	for _, body := range []string{"", "data: hello\n\n"} {
		rec := httptest.NewRecorder()
		var flushed bool
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Error(err)
			}
			flushed = rec.Flushed
			io.WriteString(w, body)
		})
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Accept-Encoding", "zstd")
		Handler(h).ServeHTTP(rec, req)
		if !flushed || rec.Code != 200 || rec.Header().Get("Content-Encoding") != "zstd" {
			t.Fatalf("flushed %v, status %d, Content-Encoding %q", flushed, rec.Code, rec.Header().Get("Content-Encoding"))
		}
		if got := decodeZstd(t, rec.Body.Bytes()); string(got) != body {
			t.Fatalf("body %q, want %q", got, body)
		}
	}
	// Without a Content-Type and nothing to sniff, the response is not
	// compressed.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "zstd")
	Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		w.Write(payload)
	})).ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "" || !bytes.Equal(rec.Body.Bytes(), payload) {
		t.Fatalf("untyped flush: Content-Encoding %q", rec.Header().Get("Content-Encoding"))
	}
}

func TestWriteHeader(t *testing.T) {
	// The first final status wins; Write without WriteHeader is 200.
	rec := do(Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusCreated)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write(payload)
		w.WriteHeader(http.StatusBadGateway)
	})), "GET", "gzip")
	if rec.Code != http.StatusCreated || !bytes.Equal(decodeGzip(t, rec.Body.Bytes()), payload) {
		t.Errorf("status %d", rec.Code)
	}
	rec = do(Handler(textHandler), "GET", "gzip")
	if rec.Code != http.StatusOK {
		t.Errorf("implicit status %d", rec.Code)
	}
	// A handler that writes nothing gets net/http's empty 200.
	rec = do(Handler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})), "GET", "gzip")
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 || rec.Header().Get("Content-Encoding") != "" {
		t.Errorf("empty handler: status %d, %d bytes, Content-Encoding %q", rec.Code, rec.Body.Len(), rec.Header().Get("Content-Encoding"))
	}
	// An invalid code panics, as in net/http.
	func() {
		defer func() {
			if recover() == nil {
				t.Error("WriteHeader(42) did not panic")
			}
		}()
		do(Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(42) })), "GET", "gzip")
	}()
	// Writing to a 204 fails as in net/http. This uses a real server:
	// httptest.ResponseRecorder returns this error only in newer Go.
	werr := make(chan error, 1)
	srv, client := newServer(t, Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
		_, err := w.Write([]byte("x"))
		werr <- err
	})))
	req, err := http.NewRequest("GET", srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if err := <-werr; err != http.ErrBodyNotAllowed {
		t.Errorf("Write after 204: %v", err)
	}
}

// A test server, with a client that leaves Accept-Encoding alone.
func newServer(t *testing.T, h http.Handler) (*httptest.Server, *http.Client) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv, &http.Client{Transport: &http.Transport{DisableCompression: true}}
}

// 103 Early Hints goes out at once and the final response is still
// compressed.
func TestInformational(t *testing.T) {
	srv, client := newServer(t, Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Link", "</style.css>; rel=preload")
		w.WriteHeader(http.StatusEarlyHints)
		w.Header().Del("Link")
		w.Header().Set("Content-Type", "text/plain")
		w.Write(payload)
	})))
	var got []int
	ctx := httptrace.WithClientTrace(context.Background(), &httptrace.ClientTrace{
		Got1xxResponse: func(code int, h textproto.MIMEHeader) error {
			got = append(got, code)
			return nil
		},
	})
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL, nil)
	req.Header.Set("Accept-Encoding", "zstd")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if len(got) != 1 || got[0] != http.StatusEarlyHints {
		t.Errorf("1xx responses %v, want [103]", got)
	}
	if resp.StatusCode != 200 || resp.Header.Get("Content-Encoding") != "zstd" || !bytes.Equal(decodeZstd(t, body), payload) {
		t.Errorf("final response: status %d, Content-Encoding %q", resp.StatusCode, resp.Header.Get("Content-Encoding"))
	}
}

func TestHijack(t *testing.T) {
	srv, client := newServer(t, Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, brw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		brw.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 5\r\nConnection: close\r\n\r\nhello")
		brw.Flush()
	})))
	req, _ := http.NewRequest("GET", srv.URL, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "hello" {
		t.Errorf("body %q", body)
	}
	// A ResponseRecorder cannot be hijacked, so neither can the wrapper.
	do(Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, _, err := http.NewResponseController(w).Hijack(); !errors.Is(err, http.ErrNotSupported) {
			t.Errorf("Hijack on a ResponseRecorder: %v", err)
		}
		if w.(*responseWriter).hijacked {
			t.Error("hijacked set after a failed Hijack")
		}
	})), "GET", "gzip")
}

// http.ResponseController reaches the server's writer through Unwrap.
func TestResponseController(t *testing.T) {
	srv, client := newServer(t, Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := w.(interface{ Unwrap() http.ResponseWriter }); !ok {
			t.Error("no Unwrap")
		}
		rc := http.NewResponseController(w)
		if err := rc.SetWriteDeadline(time.Now().Add(time.Minute)); err != nil {
			t.Errorf("SetWriteDeadline: %v", err)
		}
		w.Header().Set("Content-Type", "text/plain")
		w.Write(payload)
	})))
	req, _ := http.NewRequest("GET", srv.URL, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Equal(decodeGzip(t, body), payload) {
		t.Error("body differs")
	}
}

// A handler that panics leaves the compressed stream unterminated, and the
// encoder goes back to its pool and still writes correct output.
func TestPanic(t *testing.T) {
	for _, ae := range []string{"gzip", "zstd"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Accept-Encoding", ae)
		func() {
			defer func() {
				if recover() == nil {
					t.Fatal("no panic")
				}
			}()
			Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/plain")
				w.Write(payload)
				panic(http.ErrAbortHandler)
			})).ServeHTTP(rec, req)
		}()
		var err error
		if ae == "gzip" {
			var r *gzip.Reader
			if r, err = gzip.NewReader(rec.Body); err == nil {
				_, err = io.ReadAll(r)
			}
		} else {
			d, _ := zstd.NewReader(nil)
			_, err = d.DecodeAll(rec.Body.Bytes(), nil)
			d.Close()
		}
		if err == nil {
			t.Errorf("%s: the body of a panicked handler decodes as complete", ae)
		}
		rec = do(Handler(textHandler), "GET", ae)
		want := gzipRef(t, 6, payload)
		if ae == "zstd" {
			want = zstdRef(t, 1, 0, payload)
		}
		if !bytes.Equal(rec.Body.Bytes(), want) {
			t.Errorf("%s: output after a panic differs from a new writer's", ae)
		}
	}
}

func TestUseAfterReturn(t *testing.T) {
	var saved http.ResponseWriter
	do(Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		saved = w
		w.Header().Set("Content-Type", "text/plain")
		w.Write(payload)
	})), "GET", "zstd")
	if _, err := saved.Write([]byte("x")); err != errDone {
		t.Errorf("Write after return: %v", err)
	}
	if err := http.NewResponseController(saved).Flush(); err != errDone {
		t.Errorf("Flush after return: %v", err)
	}
}

func TestNewErrors(t *testing.T) {
	for name, opts := range map[string][]Option{
		"gzip level -3":       {GzipLevel(-3)},
		"gzip level 13":       {GzipLevel(13)},
		"zstd level 0":        {ZstdLevel(0)},
		"zstd level 20":       {ZstdLevel(20)},
		"window 512":          {ZstdWindow(512)},
		"window 3000":         {ZstdWindow(3000)},
		"window 16 MiB":       {ZstdWindow(16 << 20)},
		"negative MinSize":    {MinSize(-1)},
		"both disabled":       {DisableGzip(), DisableZstd()},
		"empty ContentTypes":  {ContentTypes(nil)},
		"bad type":            {ContentTypes([]string{"text"})},
		"bad wildcard":        {ExceptContentTypes([]string{"*/html"})},
		"empty subtype":       {ExceptContentTypes([]string{"text/"})},
		"space in media type": {ContentTypes([]string{"text /html"})},
		"skip mode 3":         {GzipSkipIncompressibleMode(flate.SkipFast + 1)},
	} {
		if _, err := New(opts...); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	for name, opts := range map[string][]Option{
		"defaults":              nil,
		"levels at the ends":    {GzipLevel(GzipMinLevel), ZstdLevel(ZstdMaxLevel)},
		"window 1 KiB":          {ZstdWindow(zstd.MinWindowSize)},
		"window 8 MiB":          {ZstdWindow(8 << 20)},
		"gzip only":             {DisableZstd()},
		"empty except list":     {ExceptContentTypes(nil)},
		"types with parameters": {ContentTypes([]string{"Text/HTML; charset=utf-8", "application/*", "*/*"})},
	} {
		if _, err := New(opts...); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestContentTypes(t *testing.T) {
	allow := mustNewConfig(t, ContentTypes([]string{"text/*", "application/json; charset=utf-8"}))
	except := mustNewConfig(t, ExceptContentTypes([]string{"image/*"}))
	all := mustNewConfig(t, ExceptContentTypes(nil))
	for _, tc := range []struct {
		c    *config
		ct   string
		want bool
	}{
		{allow, "text/html", true},
		{allow, "TEXT/CSV; charset=utf-8", true},
		{allow, "application/json", true},
		{allow, " application/json ;charset=latin1", true},
		{allow, "application/javascript", false},
		{allow, "", false},
		{allow, "garbage", false},
		{except, "image/svg+xml", false},
		{except, "text/plain", true},
		{except, "", true},
		{all, "video/mp4", true},
	} {
		if got := tc.c.allowType(tc.ct); got != tc.want {
			t.Errorf("%q with %q: %v, want %v", tc.ct, tc.c.types, got, tc.want)
		}
	}
}

func mustNewConfig(t *testing.T, opts ...Option) *config {
	t.Helper()
	c := &config{}
	for _, o := range opts {
		o(c)
	}
	for _, s := range c.types {
		p, err := parsePattern(s)
		if err != nil {
			t.Fatal(err)
		}
		c.patterns = append(c.patterns, p)
	}
	return c
}

func TestZstdWindow(t *testing.T) {
	wrap := mustNew(t, ZstdWindow(128<<10), ZstdLevel(3))
	for round := range 2 {
		rec := do(wrap(textHandler), "GET", "zstd")
		if !bytes.Equal(rec.Body.Bytes(), zstdRef(t, 3, 128<<10, payload)) {
			t.Fatalf("round %d: output differs from zstd.NewWriter with a 128 KiB window", round)
		}
	}
	// Its pools are its own: the default pools still write C's level output.
	rec := do(mustNew(t, ZstdLevel(3))(textHandler), "GET", "zstd")
	if !bytes.Equal(rec.Body.Bytes(), zstdRef(t, 3, 0, payload)) {
		t.Fatal("default output changed after using a windowed config")
	}
}

// Concurrent responses share the pools; run with -race.
func TestConcurrent(t *testing.T) {
	h := Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		n := len(payload) / (1 + len(r.URL.Query().Get("n")))
		bw := bufio.NewWriterSize(w, 3000)
		bw.Write(payload[:n])
		bw.Flush()
	}))
	var wg sync.WaitGroup
	errs := make(chan string, 64)
	for i := range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ae := []string{"gzip", "zstd", "identity"}[i%3]
			n := strings.Repeat("x", i%4)
			req := httptest.NewRequest("GET", "/?n="+n, nil)
			req.Header.Set("Accept-Encoding", ae)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			want := payload[:len(payload)/(1+len(n))]
			var got []byte
			var err error
			switch rec.Header().Get("Content-Encoding") {
			case "gzip":
				var r *gzip.Reader
				if r, err = gzip.NewReader(rec.Body); err == nil {
					got, err = io.ReadAll(r)
				}
			case "zstd":
				var d *zstd.Decoder
				if d, err = zstd.NewReader(nil); err == nil {
					got, err = d.DecodeAll(rec.Body.Bytes(), nil)
					d.Close()
				}
			default:
				got = rec.Body.Bytes()
			}
			if err != nil || !bytes.Equal(got, want) {
				errs <- fmt.Sprintf("%s: err %v, equal %v", ae, err, bytes.Equal(got, want))
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

// get sends a request with Accept-Encoding ae to url and returns the
// response, its body and the error from reading the body. The response's
// Body is already read and closed; use the returned bytes.
func get(t *testing.T, client *http.Client, url, method, ae string) (*http.Response, []byte, error) {
	t.Helper()
	req, _ := http.NewRequest(method, url, nil)
	if ae != "" {
		req.Header.Set("Accept-Encoding", ae)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return resp, body, err
}

// A body shorter than its Content-Length must not arrive as a complete
// compressed stream: the connection is reset, as net/http does without the
// middleware, and the encoder still goes back to its pool.
func TestShortBodyAborts(t *testing.T) {
	srv, client := newServer(t, Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
		if r.URL.Path == "/short" {
			w.Write(payload[:len(payload)/2])
			w.(http.Flusher).Flush() // the client gets the header and part of the body
			return
		}
		w.Write(payload)
	})))
	for _, ae := range []string{"gzip", "zstd"} {
		resp, _, err := get(t, client, srv.URL+"/short", "GET", ae)
		if resp.Header.Get("Content-Encoding") != ae {
			t.Fatalf("%s: Content-Encoding %q", ae, resp.Header.Get("Content-Encoding"))
		}
		if err == nil {
			t.Errorf("%s: short body read without error", ae)
		}
		_, body, err := get(t, client, srv.URL+"/full", "GET", ae)
		if err != nil {
			t.Fatal(err)
		}
		want := gzipRef(t, 6, payload)
		if ae == "zstd" {
			want = zstdRef(t, 1, 0, payload)
		}
		if !bytes.Equal(body, want) {
			t.Errorf("%s: output after an aborted response differs from a new writer's", ae)
		}
	}
}

// A Write past the Content-Length fails as in net/http and sends nothing;
// the body up to the Content-Length arrives complete.
func TestLongBodyRejected(t *testing.T) {
	const n = 2000
	var werr error
	var wn int
	srv, client := newServer(t, Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Length", fmt.Sprint(n))
		w.Write(payload[:n-5])
		wn, werr = w.Write(payload[n-5 : n+10])
		w.Write(payload[n-5 : n])
	})))
	resp, body, err := get(t, client, srv.URL, "GET", "gzip")
	if err != nil {
		t.Fatal(err)
	}
	if wn != 0 || werr != http.ErrContentLength {
		t.Errorf("Write past Content-Length: %d, %v", wn, werr)
	}
	if resp.Header.Get("Content-Encoding") != "gzip" || !bytes.Equal(decodeGzip(t, body), payload[:n]) {
		t.Errorf("body does not decode to the first %d bytes", n)
	}
}

// A 304's strong ETag is weakened only when the client sent back its weak
// form, which only a compressed 200 carried.
func TestNotModifiedETag(t *testing.T) {
	for _, tc := range []struct {
		ct, ce, inm, ae, want string
	}{
		{"text/plain", "", `W/"v1"`, "gzip", `W/"v1"`},
		{"", "", `W/"v1"`, "zstd", `W/"v1"`},
		{"image/png", "", `"v1"`, "gzip", `"v1"`}, // an uncompressed 200
		{"text/plain", "", `"v1"`, "gzip", `"v1"`},
		{"", "", "", "gzip", `"v1"`},
		{"", "", `W/"v2"`, "gzip", `"v1"`},
		{"text/plain", "br", `W/"v1"`, "gzip", `"v1"`},
		{"text/plain", "", `W/"v1"`, "", `"v1"`}, // not wrapped
	} {
		req := httptest.NewRequest("GET", "/", nil)
		if tc.ae != "" {
			req.Header.Set("Accept-Encoding", tc.ae)
		}
		if tc.inm != "" {
			req.Header.Set("If-None-Match", tc.inm)
		}
		rec := httptest.NewRecorder()
		Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Etag", `"v1"`)
			if tc.ct != "" {
				w.Header().Set("Content-Type", tc.ct)
			}
			if tc.ce != "" {
				w.Header().Set("Content-Encoding", tc.ce)
			}
			w.WriteHeader(http.StatusNotModified)
		})).ServeHTTP(rec, req)
		if got := rec.Header().Get("Etag"); rec.Code != 304 || got != tc.want {
			t.Errorf("%+v: ETag %q, want %q", tc, got, tc.want)
		}
	}
}

// Header changes after WriteHeader (explicit, or implied by Write) are
// ignored as in net/http, except trailers.
func TestHeaderFixedAtWriteHeader(t *testing.T) {
	srv, client := newServer(t, Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Trailer", "X-Sum")
		if r.URL.Path == "/explicit" {
			w.WriteHeader(http.StatusOK)
		} else {
			w.Write(payload[:100]) // held back: not sent yet
		}
		w.Header().Set("X-After", "1")
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set(http.TrailerPrefix+"X-Late", "2")
		if r.URL.Path == "/explicit" {
			w.Write(payload)
		} else {
			w.Write(payload[100:])
		}
		w.Header().Set("X-Sum", "1")
	})))
	for _, path := range []string{"/explicit", "/implicit"} {
		resp, body, err := get(t, client, srv.URL+path, "GET", "gzip")
		if err != nil {
			t.Fatal(err)
		}
		h := resp.Header
		if h.Get("X-After") != "" || h.Get("Content-Type") != "text/plain" || h.Get("Content-Encoding") != "gzip" {
			t.Errorf("%s: header %v", path, h)
		}
		if resp.Trailer.Get("X-Sum") != "1" || resp.Trailer.Get("X-Late") != "2" {
			t.Errorf("%s: trailer %v", path, resp.Trailer)
		}
		if !bytes.Equal(decodeGzip(t, body), payload) {
			t.Errorf("%s: body differs", path)
		}
	}
}

// A HEAD handler that sets no Content-Length and writes no body gets no
// Content-Encoding: nothing tells how the GET would be sent.
func TestHeadWithoutLength(t *testing.T) {
	srv, client := newServer(t, Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
	})))
	resp, _, _ := get(t, client, srv.URL, "HEAD", "gzip")
	if resp.Header.Get("Content-Encoding") != "" {
		t.Errorf("Content-Encoding %q", resp.Header.Get("Content-Encoding"))
	}
}

// A response that is not compressed because the request accepts no coding
// still lists Accept-Encoding in Vary when the handler replaced Vary, and
// keeps the server's ReadFrom.
func TestVaryIdentity(t *testing.T) {
	srv, client := newServer(t, Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Vary", "Origin")
		if _, ok := w.(io.ReaderFrom); !ok {
			t.Error("no ReadFrom on the identity path")
		}
		if r.URL.Path == "/flush" {
			http.NewResponseController(w).Flush() // the first send
			w.Write(payload)
			return
		}
		http.ServeContent(w, r, "a.txt", time.Unix(0, 0), bytes.NewReader(payload))
	})))
	for _, path := range []string{"/", "/flush"} {
		resp, body, err := get(t, client, srv.URL+path, "GET", "")
		if err != nil {
			t.Fatal(err)
		}
		if got := resp.Header.Values("Vary"); !equalStrings(got, []string{"Origin", "Accept-Encoding"}) {
			t.Errorf("%s: Vary %q", path, got)
		}
		if !bytes.Equal(body, payload) {
			t.Errorf("%s: body differs", path)
		}
	}
}

// hijackRecorder is a ResponseRecorder that can be hijacked; it records the
// body at that point.
type hijackRecorder struct {
	*httptest.ResponseRecorder
	hijacked bool
	atHijack []byte
}

func (h *hijackRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h.hijacked = true
	h.atHijack = append([]byte(nil), h.Body.Bytes()...)
	return nil, nil, nil
}

// unwrapOnly hides its writer's Hijack; it is reachable only by Unwrap.
type unwrapOnly struct{ http.ResponseWriter }

func (u unwrapOnly) Unwrap() http.ResponseWriter { return u.ResponseWriter }

// Hijacking after compressed output started sends the compressor's pending
// output first.
func TestHijackFlushesEncoder(t *testing.T) {
	hr := &hijackRecorder{ResponseRecorder: httptest.NewRecorder()}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write(payload[:5000])
		if _, _, err := http.NewResponseController(w).Hijack(); err != nil {
			t.Fatal(err)
		}
	})).ServeHTTP(hr, req)
	r, err := gzip.NewReader(bytes.NewReader(hr.atHijack))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(r)
	if !bytes.Equal(got, payload[:5000]) {
		t.Errorf("at Hijack the client can decode %d bytes, want 5000", len(got))
	}
	if !bytes.Equal(hr.Body.Bytes(), hr.atHijack) {
		t.Error("bytes written after Hijack")
	}
}

// A writer that can be hijacked only through Unwrap is still hijacked
// through the middleware, which sends its held-back bytes first and writes
// nothing after.
func TestHijackThroughUnwrap(t *testing.T) {
	hr := &hijackRecorder{ResponseRecorder: httptest.NewRecorder()}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write(payload[:10])
		if _, _, err := http.NewResponseController(w).Hijack(); err != nil {
			t.Fatal(err)
		}
		if !w.(*responseWriter).hijacked {
			t.Error("hijacked not set")
		}
	})).ServeHTTP(unwrapOnly{hr}, req)
	if !hr.hijacked || !bytes.Equal(hr.atHijack, payload[:10]) || !bytes.Equal(hr.Body.Bytes(), payload[:10]) {
		t.Errorf("hijacked %v, body at Hijack %q, after %q", hr.hijacked, hr.atHijack, hr.Body.Bytes())
	}
}

type failingResponse struct{ *httptest.ResponseRecorder }

func (failingResponse) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

// When sending the held-back bytes fails, Write reports how much of its
// own argument it took in.
func TestWriteCountOnError(t *testing.T) {
	var n int
	var err error
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png") // sent as is
		w.Write(payload[:24])
		n, err = w.Write(payload[:2000])
	})).ServeHTTP(failingResponse{httptest.NewRecorder()}, req)
	if err == nil || n != 1000 {
		t.Errorf("Write: %d, %v; want 1000 and an error", n, err)
	}
}

// A declared trailer set after WriteHeader but before the response is
// sent goes out only as a trailer.
func TestEarlyTrailerNotInHeader(t *testing.T) {
	srv, client := newServer(t, Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Trailer", "X-Sum")
		switch r.URL.Path {
		case "/explicit": // compressed
			w.WriteHeader(http.StatusOK)
			w.Header().Set("X-Sum", "early")
			w.Write(payload)
		case "/implicit": // compressed, header fixed by the first Write
			w.Write(payload[:100])
			w.Header().Set("X-Sum", "early")
			w.Write(payload[100:])
		case "/short": // sent as is by the underlying first Write
			w.Write(payload[:100])
			w.Header().Set("X-Sum", "early")
		}
	})))
	for _, path := range []string{"/explicit", "/implicit", "/short"} {
		resp, _, err := get(t, client, srv.URL+path, "GET", "gzip")
		if err != nil {
			t.Fatal(err)
		}
		if v := resp.Header.Values("X-Sum"); len(v) != 0 {
			t.Errorf("%s: X-Sum in the header: %q", path, v)
		}
		if resp.Trailer.Get("X-Sum") != "early" {
			t.Errorf("%s: trailer %v", path, resp.Trailer)
		}
	}
}

// A handler that replaces Vary and writes nothing still gets
// Accept-Encoding in Vary, compressing or not.
func TestVaryEmptyResponse(t *testing.T) {
	srv, client := newServer(t, Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Vary", "Origin")
	})))
	for _, ae := range []string{"", "gzip"} {
		resp, _, err := get(t, client, srv.URL, "GET", ae)
		if err != nil {
			t.Fatal(err)
		}
		if got := resp.Header.Values("Vary"); !equalStrings(got, []string{"Origin", "Accept-Encoding"}) {
			t.Errorf("Accept-Encoding %q: Vary %q", ae, got)
		}
	}
}

// The header is cloned only when a Write leaves the response held back.
func TestSnapshotOnlyWhenHeldBack(t *testing.T) {
	for _, tc := range []struct {
		n        int
		wantSnap bool
	}{{len(payload), false}, {100, true}} {
		do(Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Write(payload[:tc.n])
			if got := w.(*responseWriter).snap != nil; got != tc.wantSnap {
				t.Errorf("Write of %d bytes: snapshot %v, want %v", tc.n, got, tc.wantSnap)
			}
		})), "GET", "gzip")
	}
}

type pushRecorder struct {
	*httptest.ResponseRecorder
	pushed []string
}

func (p *pushRecorder) Push(target string, _ *http.PushOptions) error {
	p.pushed = append(p.pushed, target)
	return nil
}

func TestPush(t *testing.T) {
	for _, ae := range []string{"", "gzip"} {
		pr := &pushRecorder{ResponseRecorder: httptest.NewRecorder()}
		req := httptest.NewRequest("GET", "/", nil)
		if ae != "" {
			req.Header.Set("Accept-Encoding", ae)
		}
		Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := w.(http.Pusher).Push("/a.css", nil); err != nil {
				t.Error(err)
			}
		})).ServeHTTP(pr, req)
		if len(pr.pushed) != 1 || pr.pushed[0] != "/a.css" {
			t.Errorf("Accept-Encoding %q: pushed %q", ae, pr.pushed)
		}
		do(Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := w.(http.Pusher).Push("/a.css", nil); err != http.ErrNotSupported {
				t.Errorf("Accept-Encoding %q: Push on a ResponseRecorder: %v", ae, err)
			}
		})), "GET", ae)
	}
}

// An unsupported Hijack leaves the response undecided: it is still
// compressed afterwards.
func TestFailedHijackChangesNothing(t *testing.T) {
	rec := do(Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write(payload[:10])
		if _, _, err := w.(http.Hijacker).Hijack(); err != http.ErrNotSupported {
			t.Errorf("Hijack: %v", err)
		}
		if w.(*responseWriter).state != stateBuffering {
			t.Error("a failed Hijack committed the response")
		}
		w.Write(payload[10:])
	})), "GET", "gzip")
	if rec.Header().Get("Content-Encoding") != "gzip" || !bytes.Equal(decodeGzip(t, rec.Body.Bytes()), payload) {
		t.Errorf("Content-Encoding %q after a failed Hijack", rec.Header().Get("Content-Encoding"))
	}
}

// A Write that crosses the Content-Length while the response is still held
// back fails and sends nothing, as in net/http.
func TestLongWriteWhileHeldBack(t *testing.T) {
	const n = 2000
	var werr error
	var wn int
	srv, client := newServer(t, Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(n)) // no Content-Type: held back to sniff
		wn, werr = w.Write(payload[:2*n])
		w.Write(payload[:n])
	})))
	resp, body, err := get(t, client, srv.URL, "GET", "gzip")
	if err != nil {
		t.Fatal(err)
	}
	if wn != 0 || werr != http.ErrContentLength {
		t.Errorf("Write of %d bytes: %d, %v", 2*n, wn, werr)
	}
	if resp.Header.Get("Content-Encoding") != "gzip" || !bytes.Equal(decodeGzip(t, body), payload[:n]) {
		t.Errorf("body does not decode to the first %d bytes", n)
	}
}

// readFromRecorder records whether its ReadFrom was used.
type readFromRecorder struct {
	*httptest.ResponseRecorder
	readFrom bool
}

func (r *readFromRecorder) ReadFrom(src io.Reader) (int64, error) {
	r.readFrom = true
	return io.Copy(r.ResponseRecorder, src)
}

// An uncompressed response reaches the underlying ReadFrom (sendfile in
// net/http); the body is intact either way.
func TestReadFrom(t *testing.T) {
	png := append([]byte("\x89PNG\x0D\x0A\x1A\x0A"), payload...)
	for _, tc := range []struct {
		name     string
		h        http.HandlerFunc
		enc      string
		want     []byte
		readFrom bool
	}{
		{"ServeContent png", func(w http.ResponseWriter, r *http.Request) {
			http.ServeContent(w, r, "a.png", time.Unix(0, 0), bytes.NewReader(png))
		}, "", png, true},
		{"io.Copy sniffed png", func(w http.ResponseWriter, r *http.Request) {
			io.Copy(w, struct{ io.Reader }{bytes.NewReader(png)})
		}, "", png, true},
		{"io.Copy text", func(w http.ResponseWriter, r *http.Request) {
			io.Copy(w, struct{ io.Reader }{bytes.NewReader(payload)})
		}, "gzip", payload, false},
		{"ServeContent text", func(w http.ResponseWriter, r *http.Request) {
			http.ServeContent(w, r, "a.txt", time.Unix(0, 0), bytes.NewReader(payload))
		}, "gzip", payload, false},
	} {
		rr := &readFromRecorder{ResponseRecorder: httptest.NewRecorder()}
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		Handler(tc.h).ServeHTTP(rr, req)
		enc := rr.Header().Get("Content-Encoding")
		if enc != tc.enc || rr.readFrom != tc.readFrom {
			t.Errorf("%s: Content-Encoding %q, ReadFrom used %v", tc.name, enc, rr.readFrom)
		}
		if !bytes.Equal(decode(t, enc, rr.Body.Bytes()), tc.want) {
			t.Errorf("%s: body differs", tc.name)
		}
	}
}

// ReadFrom with a large MinSize reads in small pooled chunks instead of
// allocating MinSize bytes per call.
func TestReadFromLargeMinSize(t *testing.T) {
	const minSize = 16 << 20
	h := mustNew(t, MinSize(minSize))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		io.Copy(w, struct{ io.Reader }{bytes.NewReader(payload)})
	}))
	do(h, "GET", "gzip") // warm the pools
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	rec := do(h, "GET", "gzip")
	runtime.ReadMemStats(&after)
	if got := after.TotalAlloc - before.TotalAlloc; got > minSize/2 {
		t.Errorf("one request allocated %d bytes", got)
	}
	if rec.Header().Get("Content-Encoding") != "" || !bytes.Equal(rec.Body.Bytes(), payload) {
		t.Error("body differs")
	}
}

func TestHeldWeak(t *testing.T) {
	for _, tc := range []struct {
		etag string
		inm  []string
		want bool
	}{
		{`"a"`, []string{`W/"a"`}, true},
		{`"a"`, []string{`"a"`}, false},
		{`"a,b"`, []string{`W/"a,b"`}, true},               // comma inside the quotes
		{`"a,b"`, []string{`W/"a`, `b"`}, false},           // not one tag across lines
		{`"b"`, []string{`W/"a,b", W/"b"`}, true},          // after a tag with a comma
		{`"a"`, []string{`*`}, false},                      // "*" is not W/"a"
		{`"a"`, []string{`*, W/"a"`}, true},                // entries after "*"
		{`"a"`, []string{`"x"`, ` W/"a" `}, true},          // multiple header lines
		{`"a"`, []string{`W/a, W/"a"`}, true},              // malformed entry ignored
		{`"a"`, []string{`W/"unterminated, W/"a"`}, false}, // the quote runs on
		{`"a"`, []string{`junk W/"a"`}, false},             // not at an entry start
		{`W/"a"`, []string{`W/"a"`}, false},                // already weak
		{`"a"`, nil, false},
	} {
		w := &responseWriter{ifNoneMatch: tc.inm}
		if got := w.heldWeak(tc.etag); got != tc.want {
			t.Errorf("heldWeak(%s) with If-None-Match %q: %v, want %v", tc.etag, tc.inm, got, tc.want)
		}
	}
}

// Push reaches a Pusher further down the Unwrap chain.
func TestPushThroughUnwrap(t *testing.T) {
	for _, ae := range []string{"", "gzip"} {
		pr := &pushRecorder{ResponseRecorder: httptest.NewRecorder()}
		req := httptest.NewRequest("GET", "/", nil)
		if ae != "" {
			req.Header.Set("Accept-Encoding", ae)
		}
		Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := w.(http.Pusher).Push("/a.css", nil); err != nil {
				t.Error(err)
			}
		})).ServeHTTP(unwrapOnly{pr}, req)
		if len(pr.pushed) != 1 {
			t.Errorf("Accept-Encoding %q: pushed %q", ae, pr.pushed)
		}
	}
}

// A first Write that sends the response plain with nothing held back (here
// an empty Write with Content-Length 0) fixes the header as in net/http:
// the Write reaches the underlying writer, which sends the 200 then.
func TestEmptyFirstWriteFixesHeader(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "0")
		w.Write(nil)
		w.Header().Set("X-Late", "1")
		w.WriteHeader(http.StatusTeapot)
	})
	for _, wrapped := range []bool{false, true} {
		var handler http.Handler = h
		if wrapped {
			handler = Handler(h)
		}
		srv, client := newServer(t, handler)
		req, err := http.NewRequest("GET", srv.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Accept-Encoding", "gzip")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || resp.Header.Get("X-Late") != "" {
			t.Errorf("wrapped %v: status %d, X-Late %q", wrapped, resp.StatusCode, resp.Header.Get("X-Late"))
		}
	}
}

// The gzip encoder's incompressible-data shortcut is SkipFast by default;
// GzipSkipIncompressibleMode and GzipSkipIncompressible select the others.
// All configurations take writers from the same pools, so requests cycle
// through them; each response matches a gzip.Writer with its own setting.
func TestGzipSkipIncompressible(t *testing.T) {
	// Text, a random run, then text: the skipped run moves the block
	// boundaries, so the two settings give different bytes.
	var mixed []byte
	mixed = append(mixed, payload...)
	x := uint64(0x9e3779b97f4a7c15)
	for range 200 << 10 {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		mixed = append(mixed, byte(x>>32))
	}
	mixed = append(mixed, payload...)
	h := handlerOf("application/octet-stream", mixed)
	// DefaultCompression is the level New uses without GzipLevel.
	for _, level := range []int{gzip.DefaultCompression, 1, 6} {
		fast, safe, off := gzipRefSkip(t, level, flate.SkipFast, mixed), gzipRefSkip(t, level, flate.SkipSafe, mixed), gzipRefSkip(t, level, flate.SkipOff, mixed)
		if bytes.Equal(fast, off) || bytes.Equal(safe, off) || bytes.Equal(fast, safe) {
			t.Fatalf("level %d: the modes do not all differ on this input", level)
		}
		opts := []Option{DisableZstd()}
		if level != gzip.DefaultCompression {
			opts = append(opts, GzipLevel(level))
		}
		type cfg struct {
			name string
			opt  []Option
			want []byte
		}
		cfgs := []cfg{
			{"default", nil, fast},
			{"GzipSkipIncompressible(false)", []Option{GzipSkipIncompressible(false)}, off},
			{"GzipSkipIncompressible(true)", []Option{GzipSkipIncompressible(true)}, safe},
			{"GzipSkipIncompressibleMode(SkipFast)", []Option{GzipSkipIncompressibleMode(flate.SkipFast)}, fast},
			{"GzipSkipIncompressibleMode(SkipSafe)", []Option{GzipSkipIncompressibleMode(flate.SkipSafe)}, safe},
			{"GzipSkipIncompressibleMode(SkipOff)", []Option{GzipSkipIncompressibleMode(flate.SkipOff)}, off},
		}
		wraps := make([]func(http.Handler) http.Handler, len(cfgs))
		for i, c := range cfgs {
			w, err := New(append(append([]Option(nil), opts...), c.opt...)...)
			if err != nil {
				t.Fatal(err)
			}
			wraps[i] = w
		}
		for i := range 2 * len(cfgs) {
			c := cfgs[i%len(cfgs)]
			rec := do(wraps[i%len(cfgs)](h), "GET", "gzip")
			if rec.Header().Get("Content-Encoding") != "gzip" || !bytes.Equal(rec.Body.Bytes(), c.want) {
				t.Errorf("level %d %s (request %d): %d bytes, Content-Encoding %q; want %d bytes", level, c.name, i, rec.Body.Len(), rec.Header().Get("Content-Encoding"), len(c.want))
			}
		}
	}
}

// At NoCompression and HuffmanOnly the shortcut does nothing, and the
// pooled writer is left without it.
func TestGzipSkipIncompressibleNoEffectLevels(t *testing.T) {
	for _, level := range []int{gzip.NoCompression, gzip.HuffmanOnly} {
		var got bytes.Buffer
		w := newGzipWriter(&got, level, flate.SkipFast)
		if w.w.SkipIncompressible() {
			t.Errorf("level %d: the shortcut was turned on", level)
		}
		if _, err := w.Write(payload); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got.Bytes(), gzipRefSkip(t, level, flate.SkipOff, payload)) {
			t.Errorf("level %d: output differs from a plain writer's", level)
		}
	}
}
