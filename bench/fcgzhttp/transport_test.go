// Package fcgzhttpbench compares fcgzhttp.Transport with
// github.com/klauspost/compress/gzhttp.Transport on the client side: one
// RoundTrip, reading the decoded body to its end and closing it, per
// operation. The parent RoundTripper answers from memory with a body
// compressed beforehand, so the numbers are the transports' own cost
// (request copy, decoder from the pool, decoding), without a network.
//
//	go test -run '^$' -bench Transport -count=10 . | tee new.txt
//	benchstat -col /impl new.txt
//
// The bodies are generated JSON of 1, 4, 16 and 64 KiB, or, with
// FCGZHTTP_CORPUS set to a directory, each subdirectory of it is one size
// bucket and its files are the bodies (every file is used in turn).
package fcgzhttpbench

import (
	"bytes"
	stdgzip "compress/gzip"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/klauspost/compress/gzhttp"
	"github.com/vahid-sohrabloo/fastcompress/fcgzhttp"
)

type bucket struct {
	name   string
	bodies [][]byte // uncompressed
}

func buckets(b *testing.B) []bucket {
	dir := os.Getenv("FCGZHTTP_CORPUS")
	if dir == "" {
		var out []bucket
		for _, n := range []int{1 << 10, 4 << 10, 16 << 10, 64 << 10} {
			out = append(out, bucket{fmt.Sprintf("json-%dKiB", n>>10), [][]byte{genJSON(n)}})
		}
		return out
	}
	subs, err := os.ReadDir(dir)
	if err != nil {
		b.Fatal(err)
	}
	var out []bucket
	for _, s := range subs {
		if !s.IsDir() {
			continue
		}
		files, _ := filepath.Glob(filepath.Join(dir, s.Name(), "*"))
		sort.Strings(files)
		bk := bucket{name: s.Name()}
		for _, f := range files {
			data, err := os.ReadFile(f)
			if err != nil {
				b.Fatal(err)
			}
			bk.bodies = append(bk.bodies, data)
		}
		if len(bk.bodies) > 0 {
			out = append(out, bk)
		}
	}
	return out
}

// genJSON returns about n bytes of OpenRTB-like JSON.
func genJSON(n int) []byte {
	var b bytes.Buffer
	b.WriteString(`{"id":"resp-1","seatbid":[`)
	for i := 0; b.Len() < n-2; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"bid":[{"id":"bid-%d","impid":"imp-%d","price":%d.%02d,"adm":"<div class=\"ad\" data-slot=\"%d\">creative %x</div>","crid":"cr-%d","w":300,"h":250}],"seat":"seat-%d"}`,
			i, i%7, i%13, i*37%100, i, i*i*2654435761, i%11, i%5)
	}
	b.WriteString(`]}`)
	return b.Bytes()
}

func gzipBody(b *testing.B, data []byte) []byte {
	var buf bytes.Buffer
	w, _ := stdgzip.NewWriterLevel(&buf, 6)
	w.Write(data)
	if err := w.Close(); err != nil {
		b.Fatal(err)
	}
	return buf.Bytes()
}

// memBody is a response body read from memory; reset rewinds it, so one
// is used for every operation and the parent allocates nothing.
type memBody struct{ bytes.Reader }

func (*memBody) Close() error { return nil }

// parent answers every request with the next of the compressed bodies.
type parent struct {
	gz   [][]byte
	i    int
	body memBody
	resp http.Response
	hdr  http.Header
}

func (p *parent) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Header.Get("Accept-Encoding") == "" {
		panic("no Accept-Encoding")
	}
	b := p.gz[p.i]
	p.i = (p.i + 1) % len(p.gz)
	p.body.Reset(b)
	// A new header each time: the transports delete from it.
	p.hdr = http.Header{"Content-Encoding": {"gzip"}, "Content-Type": {"application/json"}}
	p.resp = http.Response{StatusCode: 200, Header: p.hdr, ContentLength: int64(len(b)), Body: &p.body, Request: r}
	return &p.resp, nil
}

func BenchmarkTransport(b *testing.B) {
	for _, bk := range buckets(b) {
		var gz [][]byte
		total := 0
		for _, d := range bk.bodies {
			gz = append(gz, gzipBody(b, d))
			total += len(d)
		}
		for _, impl := range []struct {
			name string
			wrap func(http.RoundTripper) http.RoundTripper
		}{
			{"klauspost", func(p http.RoundTripper) http.RoundTripper {
				return gzhttp.Transport(p, gzhttp.TransportEnableGzip(true), gzhttp.TransportEnableZstd(false))
			}},
			{"fastcompress", func(p http.RoundTripper) http.RoundTripper {
				return fcgzhttp.Transport(p, fcgzhttp.TransportEnableGzip(true), fcgzhttp.TransportEnableZstd(false))
			}},
		} {
			b.Run(fmt.Sprintf("bucket=%s/impl=%s", bk.name, impl.name), func(b *testing.B) {
				tr := impl.wrap(&parent{gz: gz})
				req, _ := http.NewRequest("POST", "http://bidder.example/openrtb", nil)
				req.Header.Set("Content-Type", "application/json")
				var out bytes.Buffer
				out.Grow(128 << 10)
				b.SetBytes(int64(total / len(bk.bodies)))
				b.ReportAllocs()
				b.ResetTimer()
				for range b.N {
					resp, err := tr.RoundTrip(req)
					if err != nil {
						b.Fatal(err)
					}
					out.Reset()
					if _, err := out.ReadFrom(resp.Body); err != nil {
						b.Fatal(err)
					}
					resp.Body.Close()
				}
			})
		}
	}
}

// TestSameBodies checks that both transports return the same bytes, so
// the benchmark compares equal work.
func TestSameBodies(t *testing.T) {
	data := genJSON(20 << 10)
	var buf bytes.Buffer
	w := stdgzip.NewWriter(&buf)
	w.Write(data)
	w.Close()
	for _, tr := range []http.RoundTripper{
		gzhttp.Transport(&parent{gz: [][]byte{buf.Bytes()}}, gzhttp.TransportEnableZstd(false)),
		fcgzhttp.Transport(&parent{gz: [][]byte{buf.Bytes()}}, fcgzhttp.TransportEnableZstd(false)),
	} {
		req, _ := http.NewRequest("GET", "http://x/", nil)
		resp, err := tr.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("%T: %d bytes, %v", tr, len(got), err)
		}
	}
}
