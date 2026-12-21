//go:build long && linux && (amd64 || arm64)

package zstd

import (
	"bytes"
	"fmt"
	"syscall"
	"testing"
)

// cmpWriter compares what it is given with want and keeps nothing.
type cmpWriter struct {
	want []byte
	n    int
	bad  int // first mismatch, -1 for none
}

func (w *cmpWriter) Write(p []byte) (int, error) {
	if w.bad < 0 && (w.n+len(p) > len(w.want) || !bytes.Equal(p, w.want[w.n:w.n+len(p)])) {
		w.bad = w.n
	}
	w.n += len(p)
	return len(p), nil
}

// TestEncodeAllOver4GiB compresses one source over 4 GiB with EncodeAll: the
// positions in the window pass 2^32, which the overflow correction must
// handle as C's moving base pointer does. The source starts with the same
// 4 MiB twice, then untouched zero pages up to 4 GiB, then 8 MiB of random
// data. A position that wraps reads the repeated start in place of the
// random end, so both the match finder and long-distance matching find
// matches that are not there.
func TestEncodeAllOver4GiB(t *testing.T) {
	const head, tail = 4 << 30, 8 << 20
	src, err := syscall.Mmap(-1, 0, head+tail, syscall.PROT_READ|syscall.PROT_WRITE,
		syscall.MAP_PRIVATE|syscall.MAP_ANON|syscall.MAP_NORESERVE)
	if err != nil {
		t.Skip("mmap:", err)
	}
	defer syscall.Munmap(src)
	x := uint64(0x9E3779B97F4A7C15)
	random := func(b []byte) {
		for i := range b {
			x ^= x << 13
			x ^= x >> 7
			x ^= x << 17
			b[i] = byte(x)
		}
	}
	random(src[:tail/2])
	copy(src[tail/2:tail], src[:tail/2])
	random(src[head:])
	for _, long := range []bool{false, true} {
		t.Run(fmt.Sprint("ldm=", long), func(t *testing.T) {
			opts := []EOption{WithEncoderLevel(SpeedFastest), WithEncoderConcurrency(1), WithEncoderCRC(false)}
			if long {
				// btopt with a 128 MiB window turns long-distance matching
				// on, whose window has its own correction.
				opts = append(opts, WithEncoderZstdLevel(16), WithWindowSize(1<<27))
			}
			// The number of long-distance sequences of each block, in order.
			var ldm []int
			ldmSeqHook = func(n int, _ bool) { ldm = append(ldm, n) }
			t.Cleanup(func() { ldmSeqHook = nil })
			enc, err := NewWriter(nil, opts...)
			if err != nil {
				t.Fatal(err)
			}
			out := enc.EncodeAll(src, nil)
			enc.Close()
			if long {
				// The repeated start has long-distance matches; the random
				// end (at least its last 64 blocks) has none.
				total, atEnd := 0, 0
				for i, n := range ldm {
					total += n
					if i >= len(ldm)-64 {
						atEnd += n
					}
				}
				if total == 0 || atEnd != 0 {
					t.Errorf("%d long-distance sequences, %d of them in the random end", total, atEnd)
				}
			} else if len(ldm) != 0 {
				t.Error("long-distance matching ran")
			}
			if len(out) < tail {
				t.Errorf("%d bytes of output cannot hold %d random bytes", len(out), tail)
			}
			dec, err := NewReader(bytes.NewReader(out))
			if err != nil {
				t.Fatal(err)
			}
			defer dec.Close()
			w := &cmpWriter{want: src, bad: -1}
			if _, err := dec.WriteTo(w); err != nil {
				t.Fatal(err)
			}
			if w.bad >= 0 || w.n != len(src) {
				t.Fatalf("decoded %d of %d bytes, first mismatch at %d", w.n, len(src), w.bad)
			}
		})
	}
}
