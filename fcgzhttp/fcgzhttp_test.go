package fcgzhttp

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/klauspost/compress/gzhttp"
	"github.com/klauspost/compress/gzhttp/writer"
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

type wrapper = func(http.Handler) http.HandlerFunc

// must fails the test when gzhttp.NewWrapper fails. gzhttp's option type
// is unexported, so the tests build each wrapper where they need it:
// must(t)(gzhttp.NewWrapper(...)).
func must(t *testing.T) func(wrapper, error) wrapper {
	return func(w wrapper, err error) wrapper {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
}

// serve runs one request with acceptEncoding through handler wrapped by
// wrap, and returns the response's Content-Encoding and body.
func serve(wrap wrapper, handler http.Handler, acceptEncoding string) (string, []byte) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", acceptEncoding)
	rec := httptest.NewRecorder()
	wrap(handler).ServeHTTP(rec, req)
	return rec.Header().Get("Content-Encoding"), rec.Body.Bytes()
}

var textHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	w.Write(payload)
})

func TestGzipThroughHandler(t *testing.T) {
	for level := GzipMinLevel; level <= GzipMaxLevel; level++ {
		t.Run(fmt.Sprint(level), func(t *testing.T) {
			enc, body := serve(must(t)(gzhttp.NewWrapper(gzhttp.Implementation(Gzip), gzhttp.ZstdImplementation(Zstd), gzhttp.CompressionLevel(level))), textHandler, "gzip")
			if enc != "gzip" {
				t.Fatalf("Content-Encoding %q, want gzip", enc)
			}
			if !bytes.Equal(decodeGzip(t, body), payload) {
				t.Fatal("decoded body differs from the payload")
			}
		})
	}
}

func TestZstdThroughHandler(t *testing.T) {
	for level := ZstdMinLevel; level <= ZstdMaxLevel; level++ {
		t.Run(fmt.Sprint(level), func(t *testing.T) {
			if testing.Short() && level > 9 && level != ZstdMaxLevel {
				t.Skip("short")
			}
			enc, body := serve(must(t)(gzhttp.NewWrapper(gzhttp.Implementation(Gzip), gzhttp.ZstdImplementation(Zstd), gzhttp.ZstdCompressionLevel(level))), textHandler, "zstd")
			if enc != "zstd" {
				t.Fatalf("Content-Encoding %q, want zstd", enc)
			}
			if !bytes.Equal(decodeZstd(t, body), payload) {
				t.Fatal("decoded body differs from the payload")
			}
		})
	}
}

// The pooled writers must write the bytes of a new writer at the same
// level, also when they come back from the pool after an earlier stream.
func TestSameAsNewWriter(t *testing.T) {
	for level := GzipMinLevel; level <= GzipMaxLevel; level++ {
		var want bytes.Buffer
		gw, err := gzip.NewWriterLevel(&want, level)
		if err != nil {
			t.Fatal(err)
		}
		gw.Write(payload)
		gw.Close()
		for round := range 3 {
			var got bytes.Buffer
			w := NewGzipWriter(&got, level)
			w.Write(payload)
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got.Bytes(), want.Bytes()) {
				t.Fatalf("gzip level %d round %d: output differs from gzip.NewWriterLevel", level, round)
			}
		}
	}
	for level := ZstdMinLevel; level <= ZstdMaxLevel; level++ {
		if testing.Short() && level > 9 && level != ZstdMaxLevel {
			continue
		}
		var want bytes.Buffer
		e, err := zstd.NewWriter(&want, zstd.WithEncoderZstdLevel(level), zstd.WithEncoderConcurrency(1))
		if err != nil {
			t.Fatal(err)
		}
		e.Write(payload)
		e.Close()
		for round := range 3 {
			var got bytes.Buffer
			w := NewZstdWriter(&got, level)
			w.Write(payload)
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got.Bytes(), want.Bytes()) {
				t.Fatalf("zstd level %d round %d: output differs from zstd.NewWriter", level, round)
			}
		}
	}
}

// A Flush from the handler sends everything written so far: the bytes the
// client has at that point decode to the first half of the payload.
func TestFlush(t *testing.T) {
	half := len(payload) / 2
	for _, ae := range []string{"gzip", "zstd"} {
		rec := httptest.NewRecorder()
		var atFlush []byte
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Write(payload[:half])
			w.(http.Flusher).Flush()
			atFlush = append([]byte(nil), rec.Body.Bytes()...)
			w.Write(payload[half:])
		})
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Accept-Encoding", ae)
		must(t)(gzhttp.NewWrapper(gzhttp.Implementation(Gzip), gzhttp.ZstdImplementation(Zstd)))(h).ServeHTTP(rec, req)
		if enc := rec.Header().Get("Content-Encoding"); enc != ae {
			t.Fatalf("Content-Encoding %q, want %s", enc, ae)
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
		if !bytes.Equal(partial, payload[:half]) {
			t.Fatalf("%s: at Flush the client can decode %d bytes, want the first %d", ae, len(partial), half)
		}
		var got []byte
		if ae == "gzip" {
			got = decodeGzip(t, rec.Body.Bytes())
		} else {
			got = decodeZstd(t, rec.Body.Bytes())
		}
		if !bytes.Equal(got, payload) {
			t.Fatalf("%s: decoded body differs from the payload", ae)
		}
	}
}

// A header set for one response (gzhttp's jitter comment) must not reach
// the next response that gets the same pooled writer.
func TestHeaderNotReused(t *testing.T) {
	for range 3 {
		w := NewGzipWriter(io.Discard, 6).(writer.GzipWriterExt)
		w.SetHeader(writer.Header{Comment: "Padding-xyz", Name: "n"})
		w.Write([]byte("hello"))
		w.Close()
	}
	var b bytes.Buffer
	w := NewGzipWriter(&b, 6)
	w.Write([]byte("hello"))
	w.Close()
	r, err := gzip.NewReader(&b)
	if err != nil {
		t.Fatal(err)
	}
	if r.Comment != "" || r.Name != "" {
		t.Fatalf("header %+v carried over from an earlier response", r.Header)
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

// A stream that fails (the client went away) leaves a writer that, back in
// the pool, still writes the bytes of a new one.
func TestReuseAfterError(t *testing.T) {
	for range 3 {
		g := NewGzipWriter(failWriter{}, 6)
		g.Write(payload)
		g.Flush()
		g.Close()
		z := NewZstdWriter(failWriter{}, 3)
		z.Write(payload)
		z.Flush()
		z.Close()
	}
	var want, got bytes.Buffer
	gw, _ := gzip.NewWriterLevel(&want, 6)
	gw.Write(payload)
	gw.Close()
	g := NewGzipWriter(&got, 6)
	g.Write(payload)
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), want.Bytes()) {
		t.Fatal("gzip: output after a failed stream differs from a new writer's")
	}
	want.Reset()
	got.Reset()
	e, _ := zstd.NewWriter(&want, zstd.WithEncoderZstdLevel(3), zstd.WithEncoderConcurrency(1))
	e.Write(payload)
	e.Close()
	z := NewZstdWriter(&got, 3)
	z.Write(payload)
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), want.Bytes()) {
		t.Fatal("zstd: output after a failed stream differs from a new writer's")
	}
}

// RandomJitter needs SetHeader (writer.GzipWriterExt) on the gzip writer.
func TestRandomJitter(t *testing.T) {
	enc, body := serve(must(t)(gzhttp.NewWrapper(gzhttp.Implementation(Gzip), gzhttp.ZstdImplementation(Zstd), gzhttp.RandomJitter(32, 0, false))), textHandler, "gzip")
	if enc != "gzip" {
		t.Fatalf("Content-Encoding %q, want gzip", enc)
	}
	r, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if r.Comment == "" {
		t.Fatal("no jitter comment in the gzip header")
	}
	got, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("decoded body differs from the payload")
	}
}

func TestSetHeader(t *testing.T) {
	var b bytes.Buffer
	w := NewGzipWriter(&b, 6).(writer.GzipWriterExt)
	w.SetHeader(writer.Header{Name: "a.txt", Comment: "c"})
	w.Write([]byte("hello"))
	w.Close()
	r, err := gzip.NewReader(&b)
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "a.txt" || r.Comment != "c" || r.OS != 255 {
		t.Fatalf("header %+v, want name a.txt, comment c, OS 255", r.Header)
	}
}

func TestLevelsOutOfRange(t *testing.T) {
	if _, err := gzhttp.NewWrapper(gzhttp.Implementation(Gzip), gzhttp.ZstdImplementation(Zstd), gzhttp.CompressionLevel(GzipMaxLevel+1)); err == nil {
		t.Error("gzip level 13 accepted")
	}
	if _, err := gzhttp.NewWrapper(gzhttp.Implementation(Gzip), gzhttp.ZstdImplementation(Zstd), gzhttp.ZstdCompressionLevel(ZstdMaxLevel+1)); err == nil {
		t.Error("zstd level 20 accepted")
	}
	// Direct calls clamp.
	var b bytes.Buffer
	w := NewZstdWriter(&b, 40)
	w.Write([]byte("hello"))
	w.Close()
	if string(decodeZstd(t, b.Bytes())) != "hello" {
		t.Fatal("clamped zstd writer output does not decode")
	}
}

func TestUseAfterClose(t *testing.T) {
	for _, w := range []interface {
		Write([]byte) (int, error)
		Flush() error
		Close() error
	}{NewGzipWriter(io.Discard, 1), NewZstdWriter(io.Discard, 1)} {
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatalf("second Close: %v", err)
		}
		if _, err := w.Write([]byte("x")); err == nil {
			t.Fatal("Write after Close succeeded")
		}
		if err := w.Flush(); err == nil {
			t.Fatal("Flush after Close succeeded")
		}
	}
}

// Concurrent responses share the pools; run with -race.
func TestConcurrent(t *testing.T) {
	h := must(t)(gzhttp.NewWrapper(gzhttp.Implementation(Gzip), gzhttp.ZstdImplementation(Zstd)))(textHandler)
	var wg sync.WaitGroup
	errs := make(chan string, 64)
	for i := range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ae := []string{"gzip", "zstd"}[i%2]
			req := httptest.NewRequest("GET", "/", nil)
			req.Header.Set("Accept-Encoding", ae)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			var got []byte
			var err error
			if ae == "gzip" {
				var r *gzip.Reader
				if r, err = gzip.NewReader(rec.Body); err == nil {
					got, err = io.ReadAll(r)
				}
			} else {
				var d *zstd.Decoder
				if d, err = zstd.NewReader(nil); err == nil {
					got, err = d.DecodeAll(rec.Body.Bytes(), nil)
					d.Close()
				}
			}
			if err != nil || !bytes.Equal(got, payload) {
				errs <- fmt.Sprintf("%s: err %v, equal %v", ae, err, bytes.Equal(got, payload))
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

func TestZstdWithWindow(t *testing.T) {
	for _, bad := range []int{0, 512, 3000, 16 << 20} {
		if _, err := ZstdWithWindow(bad); err == nil {
			t.Errorf("window %d accepted", bad)
		}
	}
	f, err := ZstdWithWindow(128 << 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, level := range []int{1, 3, 9, 19} {
		var want bytes.Buffer
		e, err := zstd.NewWriter(&want, zstd.WithEncoderZstdLevel(level), zstd.WithEncoderConcurrency(1), zstd.WithWindowSize(128<<10))
		if err != nil {
			t.Fatal(err)
		}
		e.Write(payload)
		e.Close()
		for round := range 2 {
			var got bytes.Buffer
			w := f.New(&got, level)
			w.Write(payload)
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got.Bytes(), want.Bytes()) {
				t.Fatalf("level %d round %d: output differs from zstd.NewWriter with a 128 KiB window", level, round)
			}
		}
	}
	// Its pools are its own: the default factory still writes C's level output.
	var want, got bytes.Buffer
	e, _ := zstd.NewWriter(&want, zstd.WithEncoderZstdLevel(1), zstd.WithEncoderConcurrency(1))
	e.Write(payload)
	e.Close()
	w := NewZstdWriter(&got, 1)
	w.Write(payload)
	w.Close()
	if !bytes.Equal(got.Bytes(), want.Bytes()) {
		t.Fatal("default factory output changed after using a windowed factory")
	}
	enc, body := serve(must(t)(gzhttp.NewWrapper(gzhttp.Implementation(Gzip), gzhttp.ZstdImplementation(f))), textHandler, "zstd")
	if enc != "zstd" || !bytes.Equal(decodeZstd(t, body), payload) {
		t.Fatalf("through gzhttp: Content-Encoding %q, body does not decode to the payload", enc)
	}
}
