package flate

import (
	"errors"
	"fmt"

	"github.com/vahid-sohrabloo/fastcompress/internal/appendbuf"
	"github.com/vahid-sohrabloo/fastcompress/internal/deflate"
)

// Compression levels. NoCompression, BestSpeed, BestCompression and
// DefaultCompression have the values of the standard library's
// compress/flate; Level10..Level12 (= MaxLevel) are libdeflate's slower
// near-optimal levels, which compress better than BestCompression.
const (
	NoCompression      = 0  // stored blocks only
	BestSpeed          = 1  // the fastest level
	BestCompression    = 9  // the best ratio of the standard library's levels
	DefaultCompression = -1 // an alias for level 6, as in libdeflate and zlib

	Level10  = 10 // near-optimal parsing, 2 optimization passes
	Level11  = 11 // near-optimal parsing, 4 optimization passes
	Level12  = 12 // near-optimal parsing, 10 optimization passes
	MaxLevel = Level12
)

// DefaultMaxOutput is the output limit of AppendDecompress on a new
// Decompressor (1 GiB); see Decompressor.SetMaxOutput.
const DefaultMaxOutput = 1 << 30

// A zero appendbuf.Limit means appendbuf.DefaultMaxOutput: it must be this
// one (the index is out of range otherwise).
var _ = [1]struct{}{}[DefaultMaxOutput-appendbuf.DefaultMaxOutput]

var (
	// ErrInvalidLevel is returned by NewCompressor for a level outside
	// DefaultCompression..MaxLevel (-1..12). The returned error wraps it.
	ErrInvalidLevel = deflate.ErrInvalidLevel

	// ErrShortBuffer is returned by Compress when dst is too small for the
	// compressed data. A dst of CompressBound(len(src)) bytes is always
	// large enough.
	ErrShortBuffer = errors.New("deflate: output buffer too small for the compressed data")

	// ErrBadData is returned when the compressed data is invalid
	// (libdeflate's LIBDEFLATE_BAD_DATA). For gzip and zlib it also covers
	// a bad header or checksum.
	ErrBadData = deflate.ErrBadData

	// ErrShortOutput is returned by Decompress when the data decompresses
	// to fewer than len(dst) bytes (LIBDEFLATE_SHORT_OUTPUT).
	ErrShortOutput = deflate.ErrShortOutput

	// ErrInsufficientSpace is returned when the data decompresses to more
	// than len(dst) bytes (LIBDEFLATE_INSUFFICIENT_SPACE).
	ErrInsufficientSpace = deflate.ErrInsufficientSpace

	// ErrOutputLimit is returned by AppendDecompress when the data
	// decompresses to more bytes than the Decompressor's output limit
	// (SetMaxOutput). It wraps ErrInsufficientSpace.
	ErrOutputLimit = fmt.Errorf("deflate: decompressed data exceeds the output limit: %w", ErrInsufficientSpace)
)

// CompressBound returns an upper bound on the compressed size of any input
// of at most n bytes, for every level: a dst of that size never gives
// ErrShortBuffer. It panics if n < 0.
func CompressBound(n int) int {
	return (*deflate.Compressor)(nil).CompressBound(n)
}

// A Compressor compresses whole buffers to raw DEFLATE (RFC 1951) at one
// level. Its output is byte-identical to libdeflate v1.26's
// libdeflate_deflate_compress at the same level (unless
// SetSkipIncompressibleMode, SetSmallInputTuning, SetHuffmanTable or
// SetAdaptiveHuffman is on).
//
// The zero value is not usable (its methods panic); create Compressors
// with NewCompressor. A Compressor is not safe for concurrent use; use one
// per goroutine, or a sync.Pool. It holds the level's match-finder state
// (see the package documentation for the size per level) and is meant to
// be reused.
//
// The output buffer must not overlap src: in-place compression is not
// supported and silently produces invalid data.
type Compressor struct {
	c *deflate.Compressor
}

// NewCompressor returns a Compressor for level, which must be in
// DefaultCompression..MaxLevel (-1..12). DefaultCompression is level 6.
// Any other level returns an error wrapping ErrInvalidLevel.
func NewCompressor(level int) (*Compressor, error) {
	c, err := deflate.NewCompressor(level)
	if err != nil {
		return nil, fmt.Errorf("%w %d (want %d..%d)", err, level, DefaultCompression, MaxLevel)
	}
	return &Compressor{c: c}, nil
}

// Level returns the effective compression level: 6 for a Compressor created
// with DefaultCompression, else the level it was created with.
func (c *Compressor) Level() int { return c.c.Level() }

// SkipMode selects the incompressible-data shortcut
// (Compressor.SetSkipIncompressibleMode).
type SkipMode = deflate.SkipMode

const (
	// SkipOff: no shortcut (the default).
	SkipOff = deflate.SkipOff
	// SkipSafe: a full estimate of each block.
	SkipSafe = deflate.SkipSafe
	// SkipFast: a sampled estimate, faster on incompressible data, that
	// can store data SkipSafe would compress.
	SkipFast = deflate.SkipFast
)

// SetSkipIncompressibleMode selects the incompressible-data shortcut
// (SkipOff by default). With SkipSafe, data that a cheap estimate (byte
// histograms and a sampled repeat count) deems incompressible, such as
// random bytes or already-compressed images, video and archives, is
// written as stored blocks without libdeflate's match search: many times
// faster on such data. The size stays close to libdeflate's (within a
// few hundredths of a percent on already-compressed files; each skipped
// run in mixed data can cost up to several hundred bytes through moved
// block boundaries). The output then differs from libdeflate's in and
// around those ranges (it still decodes with any DEFLATE decoder); on data
// with no such range it is byte-identical either way. Level 0 is
// unaffected.
//
// SkipFast decides from a sample of the data (a byte
// histogram of 512 bytes spread over each 64 KiB and a sparse match search,
// as klauspost/compress's fast levels do), so random or already-compressed
// data costs about as much as copying it out: on random data 15-40x as
// fast as SkipSafe. The price is size on two kinds of data, which it
// stores where SkipSafe compresses them: random-looking data with repeats
// spread thinly over it (short repeats at varying distances; more of it at
// levels 1 to 3, whose search is as sparse as klauspost/compress's levels
// 1 to 3), and data that is only a little compressible (JPEG, deflate
// streams: 0.5-2% larger). Compressible data is compressed as with
// SkipSafe. A mode out of range is SkipOff.
func (c *Compressor) SetSkipIncompressibleMode(m SkipMode) { c.c.SetSkipIncompressibleMode(m) }

// SkipIncompressibleMode returns the incompressible-data shortcut's mode
// (SetSkipIncompressibleMode).
func (c *Compressor) SkipIncompressibleMode() SkipMode { return c.c.SkipIncompressibleMode() }

// SetSmallInputTuning turns the small-input tuning on or off (off by
// default), for many small payloads compressed one by one. With it on,
// levels 1 to 6 compress inputs of any size (up to 1 GiB) faster.
//
// Level 1 compresses such an input, when it has no history (Compress,
// AppendCompress, or a Writer as its SetSmallInputTuning describes) and
// the skip mode is SkipOff or SkipFast, with a different, simpler search: one
// hash-table probe per position, skipping ahead over data without
// matches. On 1-64 KiB JSON it is about 1.2-1.9x as fast as level 1
// without the tuning (1.4-2.3x as fast as level 3 with it) for 2-5.5%
// more output. Above 64 KiB its hash covers 6 bytes instead of 4 (longer
// matches): on 1-16 MiB of JSON it is about 7x as fast, for 9-14% more
// output (on plain text 0.9x as fast, for 3% more). The first SetSmallInputTuning(true) at level 1 allocates
// its 64 KiB table. Other level 1 inputs (with history or
// SkipSafe) of at most 64 KiB use a hash table sized to the
// input (up to 8 KiB) instead of libdeflate's 128 KiB one.
//
// At level 1 a block of random-looking bytes with hardly any matches (data
// that is compressed already) is stored without building Huffman codes for
// it, about 6-9x as fast for at most 0.2% more output in our tests (random
// bytes, deflated data, PNG, JPEG).
//
// Level 2 compresses an input without history (as level 1 above) with a
// search of its own in the style of klauspost/compress's level 2: one probe
// per position of a hash table of 6 bytes, skipping ahead over data without
// matches, and some of the positions of each match indexed. On JSON and the
// Silesia corpus (4 KiB to 16 MiB) it is about 1.3-6x as fast as level 2
// without the tuning for 0-13% more output (about klauspost/compress's
// level 2 size). The first SetSmallInputTuning(true) at level 2 allocates
// its 256 KiB table.
//
// Level 3 likewise has a search of its own in the style of
// klauspost/compress's level 3 (two positions per hash tried, the longer
// match taken); on JSON and the Silesia corpus it is about
// klauspost/compress's level 3 size, smaller on JSON and XML. Its table
// takes 512 KiB.
//
// Level 4 likewise, in the style of klauspost/compress's level 4: the
// level 3 search with a hash of 5 bytes and lazy matching (a longer match
// at the next position is taken). On the Silesia corpus in 4 KiB to 1 MiB
// pieces it is about 1.1-1.3x as fast as level 4 without the tuning for
// 3.5-5% more output (0.7-3.7% less than klauspost/compress's level 4, at
// about its speed or faster). Its table takes 512 KiB.
//
// Levels 5 and 6 likewise, in the style of klauspost/compress's levels 5
// and 6: two hash tables (of 4 bytes, and of 7 bytes with two positions per
// hash, tried first), a look at the next position after a short match, and
// a look for a longer match ending past the end of each match. On the
// Silesia corpus in 4 KiB to 1 MiB pieces they are about 1.3-1.5x as fast
// as without the tuning for 2-5.5% (level 6: 1.5-5%) more output, and
// 1.1-1.25x (level 6: 1.05-1.2x) as fast as klauspost/compress's level 5
// (6) at about its size or less. Their tables take 768 KiB.
//
// Levels 2..4, on inputs with history, use match-finder hash tables
// sized to the input instead of
// libdeflate's fixed 128-192 KiB ones, which every call must clear, and a
// search tuned for small inputs (longer nice lengths, fewer positions of
// long matches indexed, no block splitting). On 1-16 KiB JSON this is about
// 1.2-1.35x faster at about the same size (level 3 is 0.1-0.3% smaller).
// On 16-64 KiB JSON they are about 1.4x faster; the output is the same size
// at level 3, 0.6% smaller at level 2 and 0.1% larger at level 4.
//
// The output then differs from libdeflate's (it still decodes with any
// DEFLATE decoder). Other levels, inputs with history of more than 64 KiB
// at levels 2..4 and inputs with history at levels 5 and 6 are unaffected.
func (c *Compressor) SetSmallInputTuning(on bool) { c.c.SetSmallInputTuning(on) }

// SmallInputTuning reports whether the small-input tuning is on
// (SetSmallInputTuning).
func (c *Compressor) SmallInputTuning() bool { return c.c.SmallInputTuning() }

// Compress compresses src into dst and returns the compressed size. If dst
// is too small it returns 0 and ErrShortBuffer; a dst of
// CompressBound(len(src)) bytes is always large enough. Bytes of dst past
// the returned size (all of dst on error) may have been overwritten. dst
// must not overlap src. Compress does not allocate,
// except once at levels 5..9 on amd64 (see "Memory and reuse" in package
// flate).
func (c *Compressor) Compress(dst, src []byte) (n int, err error) {
	n = c.c.Compress(dst, src)
	if n == 0 {
		return 0, ErrShortBuffer
	}
	return n, nil
}

// CompressBound returns CompressBound(n) (the bound is the same for every
// level).
func (c *Compressor) CompressBound(n int) int { return CompressBound(n) }

// AppendCompress appends the compressed form of src to dst and returns the
// extended slice. It grows dst if needed, so it never returns
// ErrShortBuffer: to CompressBound(len(src)) spare bytes at once for a src
// of up to about 128 KiB, step by step with the output for a larger one
// (so the result takes far less memory than src if it compresses well). The
// bytes of dst before len(dst) are not modified. The whole capacity of
// dst, not only dst[:len(dst)], must not overlap src: the compressed data
// is written into the spare capacity.
// The returned error is always nil; it is there so that the signature
// matches AppendDecompress.
func (c *Compressor) AppendCompress(dst, src []byte) ([]byte, error) {
	return appendbuf.Compress(c.c, appendbuf.Raw, dst, src), nil
}

// A Decompressor decompresses whole buffers of raw DEFLATE (RFC 1951). It
// accepts and rejects exactly the streams libdeflate v1.26's
// libdeflate_deflate_decompress{,_ex} does, with the same output and the
// same consumed input.
//
// Unlike a Compressor's, the zero value is ready to use (with
// DefaultMaxOutput as the AppendDecompress limit), as is NewDecompressor's
// result. A Decompressor is not safe for concurrent use; it holds about
// 13 KiB of decode tables and is meant to be reused.
//
// The output buffer must not overlap src: in-place decompression is not
// supported and fails with ErrBadData or silently produces wrong output.
type Decompressor struct {
	d     deflate.Decompressor
	limit appendbuf.Limit // AppendDecompress output limit; 0 means DefaultMaxOutput
	// scratch is AppendDecompress's buffer for a result in a new array
	// (appendbuf.DecompressScratch), at most appendbuf.ScratchMax bytes.
	scratch []byte
}

// NewDecompressor returns a new Decompressor.
func NewDecompressor() *Decompressor { return new(Decompressor) }

// SetMaxOutput sets the largest output, in bytes, AppendDecompress will
// produce (and allocate for) in one call; more fails with ErrOutputLimit.
// It protects against decompression bombs: a small input can decompress to
// about 1032 times its size. n <= 0 restores DefaultMaxOutput. The limit
// does not apply to Decompress and DecompressEx, whose output is bounded by
// len(dst).
func (d *Decompressor) SetMaxOutput(n int) {
	d.limit.Set(n)
}

// MaxOutput returns the AppendDecompress output limit.
func (d *Decompressor) MaxOutput() int {
	return d.limit.Get()
}

// Decompress decompresses the raw DEFLATE stream at the start of src into
// dst. The stream must decompress to exactly len(dst) bytes: fewer gives
// ErrShortOutput, more ErrInsufficientSpace; invalid data gives ErrBadData.
// Bytes of src after the end of the stream are ignored. On success n is
// len(dst). On error n is 0 and dst may have been overwritten. dst must
// not overlap src. Decompress does not allocate.
func (d *Decompressor) Decompress(dst, src []byte) (n int, err error) {
	return d.d.Decompress(dst, src)
}

// DecompressEx decompresses the raw DEFLATE stream at the start of src into
// dst, which may be larger than needed. It returns the length of the stream
// in src (nIn; bytes after it are not counted) and the decompressed size
// (nOut). Output longer than len(dst) gives ErrInsufficientSpace, invalid
// data ErrBadData; ErrShortOutput is never returned. On error nIn and nOut
// are 0. Bytes of dst past nOut may be overwritten even on success. dst
// must not overlap src. DecompressEx does not allocate.
func (d *Decompressor) DecompressEx(dst, src []byte) (nIn, nOut int, err error) {
	return d.d.DecompressEx(dst, src)
}

// AppendDecompress decompresses the raw DEFLATE stream at the start of src,
// whose decompressed size need not be known, appends the output to dst and
// returns the extended slice. sizeHint is the expected decompressed size
// (<= 0: unknown, max(4*len(src), 1024) is tried first). The stream is
// decoded into the spare capacity of dst, grown to at least sizeHint bytes;
// if that is too small, the space is doubled and the stream decoded again
// from the start, up to the output limit (SetMaxOutput, DefaultMaxOutput by
// default), past which ErrOutputLimit is returned. An exact sizeHint saves
// both time and memory. The bytes of dst before len(dst) are not modified.
// On error the returned slice has the length of dst (its capacity may have
// grown and its spare capacity been written) and the error is ErrBadData or
// ErrOutputLimit. Without sizeHint, a dst without spare capacity (such as
// nil) is not grown: the stream is decoded, with the same sizes, into a
// buffer the Decompressor keeps (up to 1 MiB), and the result is a new
// array of exactly the bytes of dst and the output.
//
// sizeHint is trusted: that many bytes are allocated before anything is
// decoded, clamped only by the output limit and by 1032 times len(src)
// plus 1 KiB, more than any input of len(src) bytes can decompress to. Do
// not pass an untrusted value, such as a gzip ISIZE trailer or a length
// field from the network, without lowering SetMaxOutput to what you are
// willing to allocate.
//
// The whole capacity of dst, not only dst[:len(dst)], must not overlap
// src: the output is decoded into the spare capacity, so a src stored
// there (for example after a header in the same buffer) is overwritten
// while it is read, giving ErrBadData or wrong output.
func (d *Decompressor) AppendDecompress(dst, src []byte, sizeHint int) ([]byte, error) {
	if sizeHint <= 0 && cap(dst) == len(dst) {
		return appendbuf.DecompressScratch(&d.d, appendbuf.Raw, &d.scratch, dst, src, d.MaxOutput(), ErrOutputLimit)
	}
	return appendbuf.Decompress(&d.d, appendbuf.Raw, dst, src, sizeHint, d.MaxOutput(), ErrOutputLimit)
}
