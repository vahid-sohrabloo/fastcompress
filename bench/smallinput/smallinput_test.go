// Package smallinput benchmarks gzip compression of many small inputs (a
// directory per size bucket, one file per input), each compressed whole
// with one reused compressor: klauspost/compress gzip (Writer Reset, Write,
// Close) at levels 1 to 3, 5 and 6 against fastcompress gzip.Compressor at levels
// 1..6 with SetSmallInputTuning off and at levels 1..4 with it on. Besides MB/s (of input) each
// result reports pct_size, the total output size in percent of the input.
//
//	SMALLINPUT_CORPUS=/path/to/buckets go test -bench . -count 10
package smallinput

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	kgzip "github.com/klauspost/compress/gzip"
	fgzip "github.com/vahid-sohrabloo/fastcompress/gzip"
)

func loadBuckets(tb testing.TB) (names []string, sets map[string][][]byte) {
	dir := os.Getenv("SMALLINPUT_CORPUS")
	if dir == "" {
		tb.Skip("SMALLINPUT_CORPUS not set")
	}
	sets = map[string][][]byte{}
	dirs, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, d := range dirs {
		files, _ := filepath.Glob(filepath.Join(d, "*"))
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				tb.Fatal(err)
			}
			sets[filepath.Base(d)] = append(sets[filepath.Base(d)], b)
		}
		if len(sets[filepath.Base(d)]) > 0 {
			names = append(names, filepath.Base(d))
		}
	}
	return names, sets
}

type compressFunc func(src []byte) []byte

func compressors(tb testing.TB) (names []string, fns map[string]compressFunc) {
	fns = map[string]compressFunc{}
	for _, l := range []int{1, 2, 3, 5, 6} {
		w, err := kgzip.NewWriterLevel(nil, l)
		if err != nil {
			tb.Fatal(err)
		}
		var buf bytes.Buffer
		name := fmt.Sprintf("klauspost_L%d", l)
		names = append(names, name)
		fns[name] = func(src []byte) []byte {
			buf.Reset()
			w.Reset(&buf)
			w.Write(src)
			w.Close()
			return buf.Bytes()
		}
	}
	for l := 1; l <= 6; l++ {
		for _, on := range []bool{false, true} {
			if on && l > 4 {
				continue // the tuning only changes levels 1..4
			}
			c, err := fgzip.NewCompressor(l)
			if err != nil {
				tb.Fatal(err)
			}
			c.SetSmallInputTuning(on)
			dst := make([]byte, 0, 256<<10)
			name := fmt.Sprintf("fast_L%d", l)
			if on {
				name += "_small"
			}
			names = append(names, name)
			fns[name] = func(src []byte) []byte {
				dst, _ = c.AppendCompress(dst[:0], src)
				return dst
			}
		}
	}
	return names, fns
}

func BenchmarkSmallInput(b *testing.B) {
	buckets, sets := loadBuckets(b)
	names, fns := compressors(b)
	for _, bk := range buckets {
		set := sets[bk]
		raw := 0
		for _, s := range set {
			raw += len(s)
		}
		for _, name := range names {
			f := fns[name]
			b.Run(bk+"/"+name, func(b *testing.B) {
				comp := 0
				for _, s := range set {
					comp += len(f(s))
				}
				b.SetBytes(int64(raw))
				for b.Loop() {
					for _, s := range set {
						f(s)
					}
				}
				b.ReportMetric(100*float64(comp)/float64(raw), "pct_size")
			})
		}
	}
}

// Every compressor's output decodes to its input.
func TestRoundTrip(t *testing.T) {
	buckets, sets := loadBuckets(t)
	names, fns := compressors(t)
	for _, bk := range buckets {
		for _, name := range names {
			for i, s := range sets[bk] {
				r, err := kgzip.NewReader(bytes.NewReader(fns[name](s)))
				if err != nil {
					t.Fatalf("%s %s %d: %v", bk, name, i, err)
				}
				var got bytes.Buffer
				if _, err := got.ReadFrom(r); err != nil || !bytes.Equal(got.Bytes(), s) {
					t.Fatalf("%s %s %d: round trip failed: %v", bk, name, i, err)
				}
			}
		}
	}
}
