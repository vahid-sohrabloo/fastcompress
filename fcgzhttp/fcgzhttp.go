// Package fcgzhttp plugs this module's gzip and zstd encoders into
// github.com/klauspost/compress/gzhttp, the HTTP compression middleware:
//
//	wrap, err := gzhttp.NewWrapper(
//		gzhttp.Implementation(fcgzhttp.Gzip),
//		gzhttp.ZstdImplementation(fcgzhttp.Zstd),
//	)
//	if err != nil {
//		log.Fatal(err)
//	}
//	http.Handle("/", wrap(handler))
//
// gzhttp keeps doing everything else: Accept-Encoding negotiation,
// content-type filtering, the minimum size, ETag and Range handling and
// BREACH jitter. Only the encoders change. It lives in its own module so the
// main module keeps no dependencies.
//
// Gzip levels are package gzip's: HuffmanOnly (-2), DefaultCompression
// (-1, level 6), NoCompression (0), and 1 to 12. gzhttp's default
// (CompressionLevel, gzip.DefaultCompression) is level 6.
//
// Zstd levels are C's 1 to 19. gzhttp's default (ZstdCompressionLevel, 1)
// is C's level 1. ZstdCompressionLevel's documentation names klauspost's
// four speeds, but this factory reads the number as C's level, so 2, 3 and 4
// are C's levels 2, 3 and 4. Levels 20 to 22 are left out: their window is
// larger than the 8 MiB that RFC 9659 allows for the zstd content coding,
// and browsers reject such frames (level 19's window is 8 MiB, level 20's
// 32 MiB). Memory per response grows with the level: compressing a 12 MB
// stream allocates about 1.5 MiB at zstd level 1, 15 MiB at level 9 and
// 90 MiB at level 19, and 3.7 MiB at gzip level 6. A server compressing
// many responses at once should stay at low levels.
//
// Writers are pooled per level and returned to the pool by Close. The
// output is the same as a new gzip.Writer or zstd.Encoder at that level.
package fcgzhttp

import (
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/klauspost/compress/gzhttp/writer"
	"github.com/vahid-sohrabloo/fastcompress/gzip"
	"github.com/vahid-sohrabloo/fastcompress/zstd"
)

// The level ranges the factories accept.
const (
	GzipMinLevel = gzip.HuffmanOnly // -2
	GzipMaxLevel = gzip.MaxLevel    // 12
	ZstdMinLevel = 1
	ZstdMaxLevel = 19 // the highest level whose window is at most 8 MiB
)

// Gzip is the factory to pass to gzhttp.Implementation.
var Gzip = writer.GzipWriterFactory{Levels: GzipLevels, New: NewGzipWriter}

// Zstd is the factory to pass to gzhttp.ZstdImplementation.
var Zstd = writer.ZstdWriterFactory{Levels: ZstdLevels, New: NewZstdWriter}

var errClosed = errors.New("fcgzhttp: writer is closed")

// GzipLevels returns the gzip level range, GzipMinLevel to GzipMaxLevel.
func GzipLevels() (min, max int) { return GzipMinLevel, GzipMaxLevel }

// ZstdLevels returns the zstd level range, ZstdMinLevel to ZstdMaxLevel.
func ZstdLevels() (min, max int) { return ZstdMinLevel, ZstdMaxLevel }

var gzipPools [GzipMaxLevel - GzipMinLevel + 1]sync.Pool

// GzipWriter is a pooled gzip.Writer. It implements writer.GzipWriterExt,
// which gzhttp's RandomJitter needs.
type GzipWriter struct {
	w     *gzip.Writer
	index int
}

// NewGzipWriter returns a pooled gzip writer at level, writing to w. A level
// outside GzipLevels is clamped to the range.
func NewGzipWriter(w io.Writer, level int) writer.GzipWriter {
	level = min(max(level, GzipMinLevel), GzipMaxLevel)
	i := level - GzipMinLevel
	gw, _ := gzipPools[i].Get().(*gzip.Writer)
	if gw == nil {
		// NewWriterLevel fails only on a level outside the range above.
		gw, _ = gzip.NewWriterLevel(w, level)
	} else {
		gw.Reset(w)
	}
	return &GzipWriter{w: gw, index: i}
}

// Write compresses p.
func (g *GzipWriter) Write(p []byte) (int, error) {
	if g.w == nil {
		return 0, errClosed
	}
	return g.w.Write(p)
}

// Flush writes the pending output (gzip.Writer.Flush).
func (g *GzipWriter) Flush() error {
	if g.w == nil {
		return errClosed
	}
	return g.w.Flush()
}

// Close ends the gzip member and returns the writer to its pool. It does
// not close the underlying writer. Later calls return nil.
func (g *GzipWriter) Close() error {
	if g.w == nil {
		return nil
	}
	err := g.w.Close()
	g.w.Reset(nil)
	gzipPools[g.index].Put(g.w)
	g.w = nil
	return err
}

// SetHeader sets the header fields that are not zero in h, as
// writer.GzipWriterExt asks; the others keep their values (OS 255 unless
// set), so OS 0 cannot be set this way. gzhttp passes only Comment. It must
// be called before the first Write, Flush or Close.
func (g *GzipWriter) SetHeader(h writer.Header) {
	if g.w == nil {
		return
	}
	if h.Comment != "" {
		g.w.Comment = h.Comment
	}
	if h.Extra != nil {
		g.w.Extra = h.Extra
	}
	if !h.ModTime.IsZero() {
		g.w.ModTime = h.ModTime
	}
	if h.Name != "" {
		g.w.Name = h.Name
	}
	if h.OS != 0 {
		g.w.OS = h.OS
	}
}

// zstdFactory holds one pool per level for one window setting.
type zstdFactory struct {
	window int // 0: C's window for the level
	pools  [ZstdMaxLevel - ZstdMinLevel + 1]sync.Pool
}

var defaultZstd zstdFactory

// ZstdWriter is a pooled zstd.Encoder.
type ZstdWriter struct {
	e    *zstd.Encoder
	pool *sync.Pool
}

// NewZstdWriter returns a pooled zstd writer at C's level, writing to w. A
// level outside ZstdLevels is clamped to the range. The encoder compresses
// on the caller's goroutine (WithEncoderConcurrency(1)).
func NewZstdWriter(w io.Writer, level int) writer.ZstdWriter {
	return defaultZstd.newWriter(w, level)
}

// ZstdWithWindow returns a factory like Zstd whose encoders use a window of
// size bytes at every level, to pass to gzhttp.ZstdImplementation. A
// smaller window finds fewer matches in large responses and saves memory
// mainly at low and middle levels, where the window is a large share of
// it: with 128 KiB (klauspost's own gzhttp encoder's window), a 12 MB
// stream allocates 1.1 MiB at level 1 (1.5 MiB with Zstd), 1.8 MiB at
// level 3 (3.7) and 11 MiB at level 9 (15), but no less at level 19,
// whose search tables do not depend on the window.
// The output is C's at that level with ZSTD_c_windowLog = log2(size), so it
// differs from Zstd's whenever size is below the level's window. size must
// be a power of two from zstd.MinWindowSize (1 KiB) to 8 MiB, the most RFC
// 9659 allows; any other size returns an error.
func ZstdWithWindow(size int) (writer.ZstdWriterFactory, error) {
	if size < zstd.MinWindowSize || size > 8<<20 || size&(size-1) != 0 {
		return writer.ZstdWriterFactory{}, fmt.Errorf("fcgzhttp: zstd window %d is not a power of two from %d to %d", size, zstd.MinWindowSize, 8<<20)
	}
	f := &zstdFactory{window: size}
	return writer.ZstdWriterFactory{Levels: ZstdLevels, New: f.newWriter}, nil
}

func (f *zstdFactory) newWriter(w io.Writer, level int) writer.ZstdWriter {
	level = min(max(level, ZstdMinLevel), ZstdMaxLevel)
	pool := &f.pools[level-ZstdMinLevel]
	e, _ := pool.Get().(*zstd.Encoder)
	if e == nil {
		opts := []zstd.EOption{zstd.WithEncoderZstdLevel(level), zstd.WithEncoderConcurrency(1)}
		if f.window != 0 {
			opts = append(opts, zstd.WithWindowSize(f.window))
		}
		// NewWriter fails only on invalid options; these are valid.
		e, _ = zstd.NewWriter(w, opts...)
	} else {
		e.Reset(w)
	}
	return &ZstdWriter{e: e, pool: pool}
}

// Write compresses p.
func (z *ZstdWriter) Write(p []byte) (int, error) {
	if z.e == nil {
		return 0, errClosed
	}
	return z.e.Write(p)
}

// Flush writes the pending output as a complete block (zstd.Encoder.Flush).
func (z *ZstdWriter) Flush() error {
	if z.e == nil {
		return errClosed
	}
	return z.e.Flush()
}

// Close ends the frame and returns the encoder to its pool. It does not
// close the underlying writer. Later calls return nil.
func (z *ZstdWriter) Close() error {
	if z.e == nil {
		return nil
	}
	err := z.e.Close()
	z.e.Reset(nil)
	z.pool.Put(z.e)
	z.e = nil
	return err
}
