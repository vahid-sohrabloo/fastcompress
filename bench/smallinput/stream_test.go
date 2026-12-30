package smallinput

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	kgzip "github.com/klauspost/compress/gzip"
	fgzip "github.com/vahid-sohrabloo/fastcompress/gzip"
)

type streamWriter interface {
	io.WriteCloser
	Reset(io.Writer)
	Flush() error
}

type countWriter int

func (c *countWriter) Write(p []byte) (int, error) { *c += countWriter(len(p)); return len(p), nil }

// BenchmarkStream compresses each file of SMALLINPUT_STREAM (a directory)
// as one stream through one reused gzip Writer: klauspost/compress at
// levels 1 to 9 against fastcompress with SetSmallInputTuning off and on
// (on: levels 1 to 6),
// written in pieces of 32 KiB, without Flush and with a Flush after every
// 4 KiB, 64 KiB and 256 KiB.
func BenchmarkStream(b *testing.B) {
	files, _ := filepath.Glob(filepath.Join(os.Getenv("SMALLINPUT_STREAM"), "*"))
	if os.Getenv("SMALLINPUT_STREAM") == "" || len(files) == 0 {
		b.Skip("SMALLINPUT_STREAM not set")
	}
	var set [][]byte
	raw := 0
	for _, f := range files {
		d, err := os.ReadFile(f)
		if err != nil {
			b.Fatal(err)
		}
		set = append(set, d)
		raw += len(d)
	}
	for _, flush := range []int{0, 4 << 10, 64 << 10, 256 << 10} {
		for l := 1; l <= 9; l++ {
			kw, err := kgzip.NewWriterLevel(nil, l)
			if err != nil {
				b.Fatal(err)
			}
			fw, err := fgzip.NewWriterLevel(nil, l)
			if err != nil {
				b.Fatal(err)
			}
			tw, _ := fgzip.NewWriterLevel(nil, l)
			tw.SetSmallInputTuning(true)
			for _, lib := range []struct {
				name string
				w    streamWriter
			}{{"klauspost", kw}, {"fast", fw}, {"fast_small", tw}} {
				if lib.name == "fast_small" && l > 6 {
					continue
				}
				b.Run(fmt.Sprintf("flush%dK/L%d/%s", flush>>10, l, lib.name), func(b *testing.B) {
					run := func() (n int) {
						for _, d := range set {
							n += stream(b, lib.w, d, flush)
						}
						return n
					}
					comp := run()
					b.SetBytes(int64(raw))
					for b.Loop() {
						run()
					}
					b.ReportMetric(100*float64(comp)/float64(raw), "pct_size")
				})
			}
		}
	}
}

func stream(b *testing.B, w streamWriter, d []byte, flush int) int {
	piece := 32 << 10
	if flush > 0 {
		piece = min(piece, flush)
	}
	var n countWriter
	w.Reset(&n)
	for done := 0; done < len(d); {
		k := min(piece, len(d)-done)
		if _, err := w.Write(d[done : done+k]); err != nil {
			b.Fatal(err)
		}
		if done += k; flush > 0 && done%flush == 0 && done < len(d) {
			if err := w.Flush(); err != nil {
				b.Fatal(err)
			}
		}
	}
	if err := w.Close(); err != nil {
		b.Fatal(err)
	}
	return int(n)
}
