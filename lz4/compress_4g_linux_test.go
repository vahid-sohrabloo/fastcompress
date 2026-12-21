//go:build linux && (amd64 || arm64)

package lz4

import (
	"syscall"
	"testing"
)

// An input above MaxInputSize whose size is small modulo 2^32 must be
// refused, not compressed as if it were that small. The mapping is never
// read, so it costs address space only.
func TestCompressOver4GiB(t *testing.T) {
	const size = 4<<30 + 1000
	src, err := syscall.Mmap(-1, 0, size, syscall.PROT_READ, syscall.MAP_PRIVATE|syscall.MAP_ANON|syscall.MAP_NORESERVE)
	if err != nil {
		t.Skipf("mmap of %d bytes: %v", size, err)
	}
	defer syscall.Munmap(src)

	if n := CompressBound(len(src)); n != 0 {
		t.Fatalf("CompressBound = %d, want 0", n)
	}
	dst := make([]byte, 100)
	if n := CompressDefault(dst, src); n != 0 {
		t.Errorf("CompressDefault = %d, want 0", n)
	}
	if n := CompressFast(dst, src, 4); n != 0 {
		t.Errorf("CompressFast = %d, want 0", n)
	}
	for _, level := range []int{3, 9, 12} {
		if n := CompressHC(dst, src, level); n != 0 {
			t.Errorf("CompressHC level %d = %d, want 0", level, n)
		}
	}
	if n, _ := CompressHCDestSize(dst, src, 9); n != 0 {
		t.Errorf("CompressHCDestSize = %d, want 0", n)
	}
}
