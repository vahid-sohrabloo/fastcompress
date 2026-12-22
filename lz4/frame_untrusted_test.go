package lz4

import (
	"bytes"
	"encoding/binary"
	"io"
	"math/rand/v2"
	"runtime"
	"runtime/debug"
	"testing"
)

// A frame header is untrusted: its content size must not drive a large
// allocation before any block is read.
func TestAppendDecompressFrameContentSizeAlloc(t *testing.T) {
	h := []byte{0x04, 0x22, 0x4D, 0x18, 1<<6 | 1<<3, 4 << 4}
	h = binary.LittleEndian.AppendUint64(h, 64<<20)
	h = append(h, headerChecksum(h[4:]))
	src := append(h, 0, 0, 0, 0) // end mark, no blocks

	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	_, err := AppendDecompressFrame(nil, src, nil)
	runtime.ReadMemStats(&b)
	if err == nil {
		t.Fatal("no error for a frame shorter than its content size")
	}
	if got := b.TotalAlloc - a.TotalAlloc; got > 1<<20 {
		t.Fatalf("a %d-byte input allocated %d bytes", len(src), got)
	}
}

// The pre-allocation still happens for an honest frame.
func TestAppendDecompressFrameContentSizeReserve(t *testing.T) {
	in := bytes.Repeat([]byte("abcdefgh"), 4096)
	var buf bytes.Buffer
	w := NewWriter(&buf, WithPreferences(Preferences{FrameInfo: FrameInfo{ContentSize: uint64(len(in))}}))
	if _, err := w.Write(in); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := AppendDecompressFrame(nil, buf.Bytes(), nil)
	if err != nil || !bytes.Equal(out, in) {
		t.Fatalf("round trip failed: %v", err)
	}
}

// Skippable frames must not grow the stack: a fatal stack overflow cannot be
// recovered.
func TestReaderManySkippableFrames(t *testing.T) {
	const n = 200000
	src := bytes.Repeat([]byte{0x50, 0x2A, 0x4D, 0x18, 0, 0, 0, 0}, n)
	defer debug.SetMaxStack(debug.SetMaxStack(1 << 20))
	done := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, NewReader(bytes.NewReader(src)))
		done <- err
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// The last block of a frame is decoded in place when the room left in dst
// is less than the maximum block size but enough for the block; corrupt or
// larger blocks still go through the scratch buffer.
func TestAppendDecompressFrameLastBlockInPlace(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	words := []string{"lz4 ", "frame ", "block ", "decode ", "in ", "place ", "\n"}
	var b []byte
	for len(b) < 300<<10 {
		b = append(b, words[r.IntN(len(words))]...)
		if r.IntN(8) == 0 {
			b = append(b, byte(r.Uint32()))
		}
	}
	in := b[:300<<10]
	for _, id := range []BlockSizeID{Block64KB, Block4MB} {
		for _, indep := range []bool{true, false} {
			prefs := Preferences{FrameInfo: FrameInfo{BlockSizeID: id, BlockIndependent: indep}}
			frame := make([]byte, CompressFrameBound(len(in), &prefs))
			n, err := CompressFrame(frame, in, &prefs)
			if err != nil {
				t.Fatal(err)
			}
			frame = frame[:n]
			for _, extra := range []int{0, 1, -1, -1000} {
				dst := make([]byte, 0, len(in)+extra)
				out, err := AppendDecompressFrame(dst, frame, nil)
				if err != nil || !bytes.Equal(out, in) {
					t.Fatalf("id %d indep %v extra %d: %v", id, indep, extra, err)
				}
			}
			// corrupt the last block: same result as the streaming decoder
			last := n - 4 - 2000
			for i := 0; i < 64; i++ {
				bad := bytes.Clone(frame)
				bad[last+r.IntN(2000)] ^= byte(1 + r.IntN(255))
				out, errA := AppendDecompressFrame(make([]byte, 0, len(in)), bad, nil)
				want, errB := io.ReadAll(NewReader(bytes.NewReader(bad)))
				if frameErrName(errA) != frameErrName(errB) || errA == nil && !bytes.Equal(out, want) {
					t.Fatalf("id %d indep %v: in place %v, stream %v", id, indep, errA, errB)
				}
			}
		}
	}
}
