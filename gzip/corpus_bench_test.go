package gzip

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// BenchmarkCorpusBuckets compresses every file of each bucket directory
// under $FASTCOMPRESS_BENCH_CORPUS (one op = the whole bucket, each file a
// separate Compress / AppendCompress call on one reused Compressor) and
// reports the total output size. Skipped when the variable is not set.
func BenchmarkCorpusBuckets(b *testing.B) {
	root := os.Getenv("FASTCOMPRESS_BENCH_CORPUS")
	if root == "" {
		b.Skip("FASTCOMPRESS_BENCH_CORPUS not set")
	}
	dirs, err := filepath.Glob(filepath.Join(root, "*"))
	if err != nil {
		b.Fatal(err)
	}
	sort.Strings(dirs)
	for _, dir := range dirs {
		names, _ := filepath.Glob(filepath.Join(dir, "*.json"))
		sort.Strings(names)
		var files [][]byte
		total := 0
		for _, name := range names {
			data, err := os.ReadFile(name)
			if err != nil {
				b.Fatal(err)
			}
			files = append(files, data)
			total += len(data)
		}
		if len(files) == 0 {
			continue
		}
		for _, level := range []int{1, 2, 3, 6} {
			c, err := NewCompressor(level)
			if err != nil {
				b.Fatal(err)
			}
			largest := 0
			for _, f := range files {
				largest = max(largest, len(f))
			}
			dst := make([]byte, c.CompressBound(largest))
			b.Run(fmt.Sprintf("%s/L%d/Compress", filepath.Base(dir), level), func(b *testing.B) {
				b.SetBytes(int64(total))
				out := 0
				for b.Loop() {
					out = 0
					for _, f := range files {
						n, err := c.Compress(dst, f)
						if err != nil {
							b.Fatal(err)
						}
						out += n
					}
				}
				b.ReportMetric(float64(out), "outB")
			})
			b.Run(fmt.Sprintf("%s/L%d/AppendCompress", filepath.Base(dir), level), func(b *testing.B) {
				b.SetBytes(int64(total))
				out := 0
				buf := make([]byte, 0, c.CompressBound(largest))
				for b.Loop() {
					out = 0
					for _, f := range files {
						r, err := c.AppendCompress(buf[:0], f)
						if err != nil {
							b.Fatal(err)
						}
						out += len(r)
					}
				}
				b.ReportMetric(float64(out), "outB")
			})
		}
	}
}
