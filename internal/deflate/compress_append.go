// Not a port: compressing a large input to the end of a slice that grows
// with the output. libdeflate needs a buffer of the worst-case size, about
// that of the input, where the output of well compressible data is several
// times smaller. Here the output starts in the spare capacity (or in a
// quarter of the input's size) and is moved to a larger slice when a block
// does not fit: flushBlock (and writeStoredRange) knows a block's exact
// size before it writes any of it, so nothing is compressed twice and the
// output is the same as into a large buffer.

package deflate

import (
	"encoding/binary"
	"hash/crc32"
	"math"
	"slices"

	"github.com/vahid-sohrabloo/fastcompress/internal/adler32"
)

const (
	// The Append methods grow the output step by step only above this bound
	// on its size; below it one allocation of the bound is cheap.
	appendGrowMin = 128 << 10
	// Spare capacity of less than 1/appendMinSpareDiv of the input is not
	// worth filling first; the output starts in a new slice with
	// 1/appendStartDiv of the input.
	appendMinSpareDiv = 16
	appendStartDiv    = 4
)

// grow replaces out by a copy with room for need more bytes: twice the
// capacity, up to growMax, or more if need requires it (slices.Grow may
// round it up).
func (w *outputBitstream) grow(need int) {
	size := w.growMax
	if c := cap(w.out); c < size/2 {
		size = 2 * c
	}
	size = max(size, w.next+need+w.growTail)
	b := slices.Grow(w.out[:w.next:w.next], size-w.next)
	w.out = b[:cap(b)-w.growTail]
	w.setFastEnd()
}

// appendGrows reports whether appending an output of at most bound bytes
// for src to dst grows dst step by step; else dst gets room for bound bytes
// at once. (At level 0 the output is as large as the input.)
func (c *Compressor) appendGrows(dst, src []byte, bound int) bool {
	return bound > appendGrowMin && bound > cap(dst)-len(dst) && len(src) > c.maxPassthroughSize
}

// appendStart returns dst with the spare capacity to start with.
func appendStart(dst, src []byte) []byte {
	if cap(dst)-len(dst) < len(src)/appendMinSpareDiv {
		dst = slices.Grow(dst, len(src)/appendStartDiv)
	}
	return dst
}

// appendDeflate appends src, compressed as by Compress, to dst, which has
// more than tail bytes of spare capacity, and leaves tail bytes of it. The
// output and the tail take at most bound bytes.
func (c *Compressor) appendDeflate(dst, src []byte, tail, bound int) []byte {
	os := &c.os
	os.init(dst[:cap(dst)-tail])
	os.next = len(dst)
	os.setFastEnd()
	os.growMax, os.growTail = len(dst)+min(bound, math.MaxInt-len(dst)), tail
	if !c.run(src) {
		panic("deflate: overflow of a growing output")
	}
	out := os.out[:os.next]
	os.out = nil
	return out
}

// AppendCompress appends the output of Compress for src to dst. Like it,
// and unlike Compress into a buffer of CompressBound(len(src)) bytes, it
// allocates only about as much as the output needs.
func (c *Compressor) AppendCompress(dst, src []byte) []byte {
	bound := c.CompressBound(len(src))
	if !c.appendGrows(dst, src, bound) {
		dst = slices.Grow(dst, bound)
		n := c.Compress(dst[len(dst):len(dst)+bound], src)
		return dst[:len(dst)+n]
	}
	return c.appendDeflate(appendStart(dst, src), src, 0, bound)
}

// AppendCompressGzip is AppendCompress with the output of CompressGzip.
func (c *Compressor) AppendCompressGzip(dst, src []byte) []byte {
	bound := c.GzipCompressBound(len(src))
	if !c.appendGrows(dst, src, bound) {
		dst = slices.Grow(dst, bound)
		n := c.CompressGzip(dst[len(dst):len(dst)+bound], src)
		return dst[:len(dst)+n]
	}
	dst = appendStart(dst, src)
	h := len(dst)
	dst = dst[:h+gzipMinHeaderSize]
	c.putGzipHeader(dst[h:])
	dst = c.appendDeflate(dst, src, gzipFooterSize, bound-gzipMinHeaderSize)
	dst = binary.LittleEndian.AppendUint32(dst, crc32.ChecksumIEEE(src))
	return binary.LittleEndian.AppendUint32(dst, uint32(len(src)))
}

// AppendCompressZlib is AppendCompress with the output of CompressZlib.
func (c *Compressor) AppendCompressZlib(dst, src []byte) []byte {
	bound := c.ZlibCompressBound(len(src))
	if !c.appendGrows(dst, src, bound) {
		dst = slices.Grow(dst, bound)
		n := c.CompressZlib(dst[len(dst):len(dst)+bound], src)
		return dst[:len(dst)+n]
	}
	dst = appendStart(dst, src)
	h := len(dst)
	dst = dst[:h+zlibMinHeaderSize]
	c.putZlibHeader(dst[h:])
	dst = c.appendDeflate(dst, src, zlibFooterSize, bound-zlibMinHeaderSize)
	return binary.BigEndian.AppendUint32(dst, adler32.Checksum(src))
}
