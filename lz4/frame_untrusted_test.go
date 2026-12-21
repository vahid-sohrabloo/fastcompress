package lz4

import (
	"bytes"
	"encoding/binary"
	"io"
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
