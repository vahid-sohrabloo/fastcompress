// Command skipbench measures the gzip compression speed and size of the
// incompressible-data shortcut (gzip.Compressor.SetSkipIncompressibleMode with flate.SkipSafe):
// ours with it off (libdeflate's code, the default), ours with it on, and
// the standard library's compress/gzip, on generated inputs (random bytes
// as in the 1 MiB external benchmark, a random 30 KiB chunk repeated, and
// text with random runs inside) and on any files given with -files
// (already-compressed files for the speed-up, Silesia for the cost on
// compressible data).
//
// Each case is compressed in a loop of whole-buffer calls on one reused
// compressor for about -secs seconds per window; the best of -iters windows
// is reported, in MB/s of input (1e6 bytes/s), with the output size as a
// percentage of the input and, for "on", its size relative to "off".
//
//	go run ./bench/cmd/skipbench -levels 1,6,9,12 -files 'bench/corpus/silesia/*'
package main

import (
	"bytes"
	stdgzip "compress/gzip"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vahid-sohrabloo/fastcompress/flate"
	"github.com/vahid-sohrabloo/fastcompress/gzip"
)

type input struct {
	name string
	data []byte
}

func main() {
	levelsFlag := flag.String("levels", "1,6,9,12", "comma-separated levels")
	files := flag.String("files", "", "comma-separated files or globs to add to the generated inputs")
	secs := flag.Float64("secs", 0.5, "seconds per timed window")
	iters := flag.Int("iters", 3, "timed windows per case (the best is reported)")
	noStd := flag.Bool("nostd", false, "skip the standard library")
	flag.Parse()

	var levels []int
	for _, s := range strings.Split(*levelsFlag, ",") {
		l, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil {
			fatal(err)
		}
		levels = append(levels, l)
	}
	inputs := generated()
	if *files != "" {
		for _, pat := range strings.Split(*files, ",") {
			paths, err := filepath.Glob(pat)
			if err != nil || len(paths) == 0 {
				fatal(fmt.Errorf("%s: no files (%v)", pat, err))
			}
			for _, p := range paths {
				b, err := os.ReadFile(p)
				if err != nil {
					fatal(err)
				}
				inputs = append(inputs, input{filepath.Base(p), b})
			}
		}
	}

	window := time.Duration(*secs * float64(time.Second))
	fmt.Printf("%-24s %5s %10s | %10s %8s | %10s %8s %9s | %10s %8s\n", "input", "level", "size",
		"off MB/s", "off %", "on MB/s", "on %", "on/off", "std MB/s", "std %")
	for _, in := range inputs {
		for _, level := range levels {
			offSpeed, offSize := measureOurs(in.data, level, false, window, *iters)
			onSpeed, onSize := measureOurs(in.data, level, true, window, *iters)
			line := fmt.Sprintf("%-24s %5d %10d | %10.1f %7.3f%% | %10.1f %7.3f%% %+8.3f%% |", in.name, level,
				len(in.data), offSpeed, pct(offSize, len(in.data)), onSpeed, pct(onSize, len(in.data)),
				100*float64(onSize-offSize)/float64(offSize))
			if !*noStd && level <= 9 {
				stdSpeed, stdSize := measureStd(in.data, level, window, *iters)
				line += fmt.Sprintf(" %10.1f %7.3f%%", stdSpeed, pct(stdSize, len(in.data)))
			}
			fmt.Println(line)
		}
	}
}

// generated returns the built-in inputs.
func generated() []input {
	r := rand.New(rand.NewPCG(1, 2))
	rnd := func(n int) []byte {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(r.Uint32())
		}
		return b
	}
	words := strings.Fields("the quick brown fox jumps over a lazy dog while compressing " +
		"stream chunk deflate history window flush block literal match offset length")
	text := func(n int) []byte {
		var b []byte
		for len(b) < n {
			b = append(b, words[r.IntN(len(words))]...)
			b = append(b, ' ')
			if r.IntN(12) == 0 {
				b = append(b, '\n')
			}
		}
		return b[:n]
	}
	mixed := append(append(append(text(4<<20), rnd(4<<20)...), text(4<<20)...), rnd(64<<10)...)
	return []input{
		{"random-1MiB", rnd(1 << 20)},
		{"random-64KiB", rnd(64 << 10)},
		{"random-16MiB", rnd(16 << 20)},
		{"repeat-30KiB-random", bytes.Repeat(rnd(30<<10), 64)},
		{"text-random-text-12MiB", mixed},
		{"text-4MiB", text(4 << 20)},
	}
}

// measureOurs returns the best speed (MB/s) of -iters windows and the
// output size of gzip.Compressor at level with the shortcut on or off.
func measureOurs(src []byte, level int, on bool, window time.Duration, iters int) (float64, int) {
	c, err := gzip.NewCompressor(level)
	if err != nil {
		fatal(err)
	}
	if on {
		c.SetSkipIncompressibleMode(flate.SkipSafe)
	}
	dst := make([]byte, c.CompressBound(len(src)))
	n, err := c.Compress(dst, src)
	if err != nil {
		fatal(err)
	}
	return best(src, window, iters, func() {
		if _, err := c.Compress(dst, src); err != nil {
			fatal(err)
		}
	}), n
}

// measureStd is measureOurs for compress/gzip (Reset on one Writer).
func measureStd(src []byte, level int, window time.Duration, iters int) (float64, int) {
	var b bytes.Buffer
	b.Grow(len(src) + len(src)/100 + 1024)
	w, err := stdgzip.NewWriterLevel(&b, level)
	if err != nil {
		fatal(err)
	}
	run := func() {
		b.Reset()
		w.Reset(&b)
		if _, err := w.Write(src); err != nil {
			fatal(err)
		}
		if err := w.Close(); err != nil {
			fatal(err)
		}
	}
	run()
	n := b.Len()
	return best(src, window, iters, run), n
}

// best runs f in windows of at least window and returns the best mean
// speed of iters windows in MB/s of src.
func best(src []byte, window time.Duration, iters int, f func()) float64 {
	top := 0.0
	for range iters {
		start := time.Now()
		passes := 0
		for time.Since(start) < window {
			f()
			passes++
		}
		mbs := float64(len(src)) * float64(passes) / time.Since(start).Seconds() / 1e6
		top = max(top, mbs)
	}
	return top
}

func pct(n, of int) float64 { return 100 * float64(n) / float64(of) }

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "skipbench:", err)
	os.Exit(1)
}
