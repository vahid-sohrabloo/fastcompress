# fastcompress

[![Go Reference](https://pkg.go.dev/badge/github.com/vahid-sohrabloo/fastcompress.svg)](https://pkg.go.dev/github.com/vahid-sohrabloo/fastcompress)
[![CI](https://github.com/vahid-sohrabloo/fastcompress/actions/workflows/ci.yml/badge.svg)](https://github.com/vahid-sohrabloo/fastcompress/actions/workflows/ci.yml)
[![License: BSD-3-Clause](https://img.shields.io/badge/license-BSD--3--Clause-blue.svg)](LICENSE)

Go ports of three C compression libraries (no cgo, no dependencies), with
output byte-identical to C and speed at or near C's:

| package | port of | API |
|---|---|---|
| `zstd` | [zstd](https://github.com/facebook/zstd) v1.5.7, levels 1 to 22 | the API of [klauspost/compress/zstd](https://github.com/klauspost/compress) |
| `flate`, `gzip`, `zlib` | [libdeflate](https://github.com/ebiggers/libdeflate) v1.26, levels 0 to 12 | the standard library's `compress/*` streams, plus libdeflate's whole-buffer API |
| `lz4` | [lz4](https://github.com/lz4/lz4) v1.11.1, levels 1 to 12 | C's block, HC and frame API, plus `io.Writer`/`io.Reader` |

No cgo and no dependencies. This is not assembly-free: the hot loops are
written in Go assembly for amd64 and arm64, and every other platform (and the
`noasm` or `purego` build tags) runs the same algorithms in plain Go, which is
slower (see [BENCHMARKS.md](BENCHMARKS.md)).
The decoders are written for untrusted input (see [Safety](#safety)).

```
go get github.com/vahid-sohrabloo/fastcompress
```

## Speed

![Every library's speed against fastcompress](bench/img/headline.svg)

- **Faster than the other Go libraries**, for compression and
  decompression, in all three formats, with one exception: klauspost's two
  fastest DEFLATE levels are as fast as our fastest default level, with
  output 6-9% larger (the opt-in
  [`SetSmallInputTuning`](#small-inputs) is faster there too). At the same output size, klauspost
  needs about **1.8x our time** to compress zstd and **1.8x** to compress
  DEFLATE, Go's `compress/flate` about **2.1x**, and pierrec/lz4 about
  **1.7x**; to decompress, Go's `compress/flate` needs **4.4x** our time,
  klauspost **3.4x** (DEFLATE) and **1.2x** (zstd), pierrec/lz4 **1.2x**.
- **As fast as C**, with C's exact output: zstd and LZ4 within a few
  percent of the C library either way, DEFLATE compression about 26% faster
  than libdeflate (the grey bars). Sorted `uint64` columns (timestamps,
  ids) decode faster than C on amd64: 1.3x to 1.4x with zstd, 2.3x to 3.9x
  with LZ4.

Single-threaded, one core, Silesia corpus. Every number, chart and method
is in **[BENCHMARKS.md](BENCHMARKS.md)**.

### Small inputs

On many small payloads (API responses, RPC messages, log records) there are
two ways to run DEFLATE, and both are faster than klauspost/compress at
about the same output size. Inputs of 4, 16 and 64 KiB (Silesia cut into pieces, each compressed
whole with one reused gzip compressor):

| You want | Use | Compared with klauspost | Speed: 4 / 16 / 64 KiB | Output |
|---|---|---|---|---|
| The fastest | `SetSmallInputTuning`, level 1 | level 1 | 1.21x / 1.12x / 1.16x | 4.9-5.9% smaller |
| A middle level, faster | `SetSmallInputTuning`, level 3 | level 3 | 1.40x / 1.36x / 1.28x | 0.6% smaller to 0.5% larger |
| Their default size, faster | `SetSmallInputTuning`, level 6 | level 6 | 1.32x / 1.33x / 1.32x | 0.1-1.0% smaller |
| libdeflate's exact bytes | default, level 1 | level 6 (5 at 64 KiB), the same size | 1.5x / 1.9x / 1.8x | 0.1% smaller to 1.1% larger |
| The smallest output | default, level 9 | level 9 | 2.09x / 2.23x / 2.11x | 2.0-2.5% smaller |

**`SetSmallInputTuning(true)`** is the switch for small payloads. By
default every level runs libdeflate's match search, which is built to get
the smallest output out of each level, not for speed on a few KiB. With the tuning on, levels 1 to 6 run searches made for small
inputs instead (hash tables sized to the input, in assembly on amd64):

```go
c, _ := gzip.NewCompressor(6) // also flate and zlib; levels 1 to 6
c.SetSmallInputTuning(true)   // once; the Compressor is reused
out, _ := c.AppendCompress(dst[:0], payload)
```

- **Gain:** 1.1x to 2.1x the speed of the same level without it, and 1.12x
  to 1.50x klauspost's speed at the same level number.
- **Cost:** the output is 3-9% larger than without it (about klauspost's
  size or smaller), and it is no longer byte-for-byte libdeflate's. Any
  DEFLATE, gzip or zlib decoder reads it.
- **Memory:** 64 KiB more at level 1, up to 768 KiB at levels 5 and 6,
  allocated once per compressor.
- **Scope:** off by default. A `Compressor` uses it for every input, a
  streaming `Writer` for streams of any length, flushed or not. Levels 7 to
  12 are not changed by it, nor (but for small inputs) are levels 1 to 6
  with `SkipSafe`.
- **Streams:** through a gzip `Writer` (`bench/smallinput`,
  `BenchmarkStream`: five Silesia files), levels 1 to 6 run at 1.15x to
  1.50x klauspost's speed, without `Flush` and with one every 4, 64 or
  256 KiB, for output from 3.9% smaller to 2.3% larger.

Leave it off when you need libdeflate's exact output or the smallest size.
The default levels do more work per level number than klauspost's and write
4-10% less, so level for level they are slower on small inputs at levels 1
to 6 (0.67x to 0.98x; even or ahead only at levels 4 and 6 on 4 KiB) and
faster at levels 7 to 9 (1.26x to 2.23x); compare
at equal size, as in the table, or turn the tuning on.

Decompressing blocks of 1, 4 and 16 KiB runs at 105%, 102% and 100-101% of
libdeflate's speed. For payloads that may already be compressed, see
[Incompressible data](#incompressible-data).
Full tables: [BENCHMARKS.md](BENCHMARKS.md#deflate-gzip-and-zlib).

### Incompressible data

Data that is already compressed (images, video, archives, zstd or gzip
output) or random gets hardly any smaller, if at all. By default DEFLATE
still runs libdeflate's full match search over it and then, most of the
time, stores it, at 110 to 280 MB/s.
`SetSkipIncompressibleMode(flate.SkipFast)` finds such data from a sample
and stores it without the search. On zstd output (gzip, one reused
`Compressor`, MB/s of input):

| Level | Input | Default | `SkipFast` | klauspost, same level |
|---|---|---|---|---|
| 1 | 4 KiB | 278 | 4,190 (15x) | 5,340 |
| 1 | 64 KiB | 177 | 14,400 (81x) | 10,100 |
| 1 | 1 MiB | 160 | 15,500 (97x) | 9,170 |
| 6 | 4 KiB | 201 | 3,640 (18x) | 1,830 |
| 6 | 64 KiB | 122 | 9,500 (78x) | 4,450 |
| 6 | 1 MiB | 111 | 7,110 (64x) | 5,210 |
| 9 | 4 KiB | 201 | 1,070 (5.3x) | 113 |
| 9 | 64 KiB | 122 | 1,210 (9.9x) | 193 |
| 9 | 1 MiB | 111 | 1,120 (10x) | 203 |

The output has the same size in all three columns (stored, 100% of the
input). Random bytes run within 10% of these speeds with `SkipFast`, gzip
output at 56% to 100% of them.

```go
c, _ := gzip.NewCompressor(6)               // also flate and zlib, and their Writers
c.SetSkipIncompressibleMode(flate.SkipFast) // once; the Compressor is reused
out, _ := c.AppendCompress(dst[:0], payload)
```

- **Gain:** 14x to 100x the default speed on data that does not compress at
  levels 1 to 6, and 4.9x to 10x at level 9. Against klauspost, which
  skips such data at its levels 1 to 6 only: 1.2x to 2.2x at level 6, 1.4x
  to 1.7x at level 1 from 64 KiB on, 4x to 10x at level 9. The one case
  where klauspost is faster is level 1 on 4 KiB (0.8x).
- **Compressible data** keeps its speed and its size: on Silesia in pieces
  of 4 KiB to 1 MiB every level ran at 0.98x to 1.02x of the speed without
  it (default levels 1 to 9, and levels 1 to 6 with `SetSmallInputTuning`),
  with the same output up to 64 KiB and at most 0.25% more at 1 MiB. Where
  text and random data alternate, the output is 1-6%
  smaller than the default's and level 1 is 1.3x to 1.7x as fast.
- **Cost:** it judges from a sample, so data that would compress only a
  little is stored too. Random bytes with a few repeats, which the default
  gets down to 95-98%, came out 2.6-5.4% larger at levels 1 and 6
  (klauspost stores them as well), and gzip output 0.1-0.15% larger.
- **Memory:** about 50 KiB more per compressor.
- **Scope:** off by default. Where it skips, the output is no longer
  libdeflate's bytes; any decoder reads it.
- **With `SetSmallInputTuning`:** the tuned searches already pass
  incompressible data at 2 to 16 GB/s, so `SkipFast` adds little: 1.1x at
  level 1 on 4 KiB and nothing above; at level 6 it is 1.8x at 4 KiB and
  slower from 64 KiB on (0.53x to 0.85x, still 6.8 GB/s or more).
- **`SkipSafe`** reads all of the data before it stores any. In these
  measurements it kept the default's size (at most 0.02% more; on other
  mixed data up to 0.6%, see below) and gained less: on zstd output and
  random bytes at level 6, 3x at 64 KiB and 7x at 1 MiB; on gzip output
  1.5x to 1.8x; at 4 KiB nothing, and it costs nothing there (0.98x to
  1.02x of the default). Choose it when a few percent of
  size on barely compressible data matter more than speed.

Every row, with levels 1 and 9, more inputs and the cases where it does
not pay: [BENCHMARKS.md](BENCHMARKS.md#deflate-gzip-and-zlib).

### Levels are not the same across libraries

Our levels are the C libraries' levels, and the same number in another Go
library does a different amount of work. Our DEFLATE level 6 is
libdeflate's level 6. It writes about 4% smaller output than level 6 in
`compress/flate` or klauspost, at 0.9x klauspost's speed and 1.1x
`compress/flate`'s. When you switch, choose the
level that gives the same output size, not the same number. Each table
gives our fastest level whose output is the same size or smaller, and how
fast it is compared with the other library's level (Silesia, one core):

| `compress/flate` or klauspost DEFLATE level | Our level | Speed vs klauspost | Speed vs `compress/flate` |
|---|---|---|---|
| 1 to 4 | 1 | 1.0x to 1.6x | 1.2x to 1.9x |
| 5 | 2 | 1.4x | 1.6x |
| 6 (their default) | 3 | 1.3x | 1.6x |
| 7 to 9 | 5 | 1.8x to 7.0x | 2.0x to 8.1x |

| klauspost zstd `EncoderLevel` | Our C level (`WithEncoderZstdLevel`) | Speed vs klauspost |
|---|---|---|
| `SpeedFastest` | 1 | 1.6x |
| `SpeedDefault` | 3 | 1.3x |
| `SpeedBetterCompression` | 4 | 1.8x |
| `SpeedBestCompression` | 8 | 2.3x |

Our zstd `EncoderLevel`s run C's levels 1, 3, 7 and 11 (see
[Encoder output](#encoder-output)). They give smaller output than
klauspost's level of the same name at all four, and they are faster except
at `SpeedBetterCompression` (C level 7, about 0.7x klauspost's speed). To
match klauspost's output size instead, use `WithEncoderZstdLevel` with the
level in the table.

| pierrec/lz4 level | Our level | Speed vs pierrec |
|---|---|---|
| `Fast` (default) | 1 | 1.5x (output 0.4% larger) |
| `Level1` to `Level9` | 3 | 1.5x to 2.1x |

## Quick start

```go
import (
	"bytes"

	"github.com/vahid-sohrabloo/fastcompress/gzip"
	"github.com/vahid-sohrabloo/fastcompress/lz4"
	"github.com/vahid-sohrabloo/fastcompress/zstd"
)

// zstd: the klauspost/compress/zstd API; output is C zstd's at the same level.
enc, _ := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault))
compressed := enc.EncodeAll(data, nil)
dec, _ := zstd.NewReader(nil)
plain, err := dec.DecodeAll(compressed, nil)

// gzip: a drop-in for compress/gzip ...
var buf bytes.Buffer
w := gzip.NewWriter(&buf)
w.Write(data)
w.Close()
// ... or libdeflate's whole-buffer API (levels 0 to 12).
c, _ := gzip.NewCompressor(9)
gz, err := c.AppendCompress(nil, data)
out, err := gzip.NewDecompressor().AppendDecompress(nil, gz, len(data))

// lz4: frames through io.Writer / io.Reader, or C's block functions.
var lzBuf bytes.Buffer
zw := lz4.NewWriter(&lzBuf, lz4.WithLevel(9))
zw.Write(data)
zw.Close()
zr := lz4.NewReader(&lzBuf)
```

Each package's documentation has the full API; the sections below cover how
it maps to C, what differs, the tests and the speed.

**Byte-identical to C** means: for the same input and parameters, the
compressed bytes equal the C library's, checked by differential tests
against the C code over the Silesia corpus and fuzzing. The decoders accept
and reject what C accepts and rejects, with C's error class. The few
deliberate differences are listed per package
([zstd](#deliberate-api-differences), [DEFLATE](#deflate-gzip-and-zlib),
[LZ4](#lz4)).

## Switching from klauspost/compress

For zstd, change the import path; the calls stay the same:

```diff
-import "github.com/klauspost/compress/zstd"
+import "github.com/vahid-sohrabloo/fastcompress/zstd"
```

What you may notice:

- **The compressed bytes are C zstd's, not klauspost's.** Sizes and bytes
  differ at the same level; any zstd decoder reads both. The four `Speed*`
  levels are C's levels 1, 3, 7 and 11, and `WithEncoderZstdLevel` takes any
  of C's 1 to 22.
- **Two encoder options are accepted and do nothing:** `WithLowerEncoderMem`
  and `WithSingleSegment`. All the other options, and all the decoder
  options, have an effect.
- **`WithConcurrentBlocks(true)` runs C's multithreaded compressor.** Its
  output is the same for any worker count, but it is not the single-threaded
  output.
- **The streaming `Writer` compresses in the background**, as klauspost's
  does, so an error of your `io.Writer` can come from a later `Write`,
  `ReadFrom`, `Flush` or `Close`.
- **Only `zstd`, `flate`, `gzip`, `zlib` and `lz4` are here.** klauspost's
  other packages (such as `s2` and `snappy`) are not ported.

The full list is under [Deliberate API differences](#deliberate-api-differences).

### HTTP compression middleware

The separate `fcgzhttp` module is HTTP middleware that compresses
responses with this module's gzip and zstd encoders:

```go
import "github.com/vahid-sohrabloo/fastcompress/fcgzhttp"

http.Handle("/", fcgzhttp.Handler(handler)) // defaults

wrap, err := fcgzhttp.New(fcgzhttp.ZstdLevel(3), fcgzhttp.MinSize(512))
if err != nil {
	log.Fatal(err)
}
http.Handle("/", wrap(handler))
```

It picks zstd or gzip from Accept-Encoding (q-values, then zstd on a tie),
adds `Vary: Accept-Encoding`, and leaves alone responses that are short
(under 1024 bytes by default), already encoded, partial (206), bodiless or
of an already-compressed type. A compressed response loses Content-Length
and Accept-Ranges, and a strong ETag becomes weak. Flush, Hijack and
`http.ResponseController` work through it.

Gzip levels are -2 to 12 (default 6). Zstd levels are C's 1 to 19 (default
1, the cheapest in memory per response): levels 20 to 22 need a window
larger than the 8 MiB that HTTP's zstd coding allows (RFC 9659).
`fcgzhttp.ZstdWindow(128 << 10)` sets the window; one smaller than the
level's own can use less memory per pooled encoder at low and middle
levels, while a larger one uses more.

The gzip encoder skips the match search on parts of a body that do not
compress (`SetSkipIncompressibleMode`, see
[DEFLATE, gzip and zlib](#deflate-gzip-and-zlib)), with `flate.SkipFast` by
default, so a random or already-compressed body sent under a type that is
not excepted costs far less CPU: at level 6 random data compresses about
20-55x as fast as without it. A body with nothing incompressible in it comes
out the same, at the same speed. `SkipFast` decides from a sample and can
store data that only just compresses (0.5-2% larger on JPEG);
`fcgzhttp.GzipSkipIncompressibleMode(flate.SkipSafe)` reads all of it, and
`flate.SkipOff` turns it off, for
libdeflate's exact bytes.

On the client side, `fcgzhttp.Transport` wraps an `http.RoundTripper` (nil
for `http.DefaultTransport`) the way `gzhttp.Transport` from
klauspost/compress does, with the same options, named the same:

```go
client := &http.Client{Transport: fcgzhttp.Transport(nil,
	fcgzhttp.TransportEnableZstd(false))}
```

It adds Accept-Encoding to requests that have none (and are not HEAD or
Range requests), decodes gzip and zstd responses with pooled decoders as the
body is read, and removes Content-Encoding and Content-Length from them. A
request that sets Accept-Encoding itself gets its response as it was sent.
On gzip-encoded JSON responses of 1 to 64 KiB (bid requests from a real
OpenRTB service), a round trip that reads the whole body is 1.4 to 3.1
times as fast as with `gzhttp.Transport` v1.20.5 (more for larger bodies),
on one core of an AMD EPYC 9454P ([bench/fcgzhttp](bench/fcgzhttp)).

fcgzhttp v0.2.0 replaced the v0.1 API, an adapter that plugged these
encoders into another middleware, with this one; the `Gzip`, `Zstd` and
`ZstdWithWindow` factories are gone.

## Encoder output

Each `EncoderLevel` runs C's compression level: `SpeedFastest` 1,
`SpeedDefault` 3, `SpeedBetterCompression` 7, `SpeedBestCompression` 11.
The output is byte-identical to C zstd v1.5.7 with the same parameters,
except that `WithEncoderDictRaw` writes its dictionary ID into the frame
header (C writes none for raw content); everything after that field is C's.

## Decoder

`NewReader` and `Decoder` (`DecodeAll`, the streaming `io.Reader`,
`WriteTo`), dictionaries, `ZipDecompressor` and `SnappyConverter` are
ported from C's `zstd_decompress*.c` and `huf_decompress.c`. Output and
error class are checked against C v1.5.7 by differential tests over a
corpus of C-made frames, and fuzz targets compare the paths against each
other (`DecodeAll`, streaming at any input cut, concurrent streaming, and
any `dst` capacity). C errors map to the klauspost sentinels.

### Safety

The decoder is written for untrusted input: corrupt, truncated or hostile
data returns an error, never a panic or an out-of-bounds access, and memory
is bounded by `WithDecoderMaxMemory`. CI enforces this:

- `scripts/decodercheck.sh`: no decoder file imports `unsafe` or calls
  `recover` (one exception: the streaming pipeline re-raises a panic of the
  caller's `io.Reader` on the caller's goroutine). Decoder assembly needs a
  `// BOUNDS:` proof per routine and a fuzz target comparing it with the Go
  code.
- `scripts/fuzz.sh`: every fuzz target runs for 20 s per push (amd64),
  and for 10 minutes nightly on amd64 and arm64, with the assembly on, off
  and (amd64) without BMI2. Every target's seed corpus also runs as a test,
  with and without the `noasm` tag.
- A coverage gate: each Huffman, FSE and zstd decoder file
  (`zstd_decompress*.go`, `huf_decompress*.go`, `fse_decompress*.go` and
  `internal/fse/entropy_common.go`) must stay at 95% statement coverage or more.

## Deliberate API differences

- `WithHugePages` is an extension (not a klauspost option): it backs the
  large match tables with transparent huge pages on Linux. Speed only; off by
  default.
- `WithSingleSegment` is accepted and ignored: the frame header follows C's
  automatic choice, so output stays identical to C.
- `WithConcurrentBlocks(true)` with `WithEncoderConcurrency(n)`, `n > 1`, is
  C's multithreaded compressor (zstdmt, `ZSTD_c_nbWorkers = n`) for the
  streaming Writer and for `EncodeAll` inputs above 512 KiB: the input is cut
  into C's jobs (`ZSTD_c_jobSize` and `ZSTD_c_overlapLog` at C's defaults)
  that up to `n` goroutines compress at once. The output is byte-identical to
  C v1.5.7 with `nbWorkers` set, and the same for every `n > 1` (C's is the
  same for every `nbWorkers >= 1`), but it is not the single-threaded output.
  With `n = 1` the flag has no effect. C's rsyncable mode is not available.
  `WithLowerEncoderMem` is accepted and has no effect. Without
  `WithConcurrentBlocks`, encoding is single-threaded per call (C's
  `nbWorkers = 0`): `WithEncoderConcurrency(n)` caps the number of concurrent
  `EncodeAll` calls; with `n > 1` (the default on multi-core machines) the
  streaming Writer compresses on a background goroutine while `Write` fills
  the next 512 KiB buffer, as klauspost's does. The output is byte-identical
  either way, and `n = 1` keeps the stream synchronous.
- `BuildDict` returns C's `ZDICT_finalizeDictionary` output. Non-zero
  `Offsets` replace C's starting repcodes {1, 4, 8} (the history is
  zero-padded in front up to the largest); `CompatV155` changes nothing, as
  C's dictionaries already load in zstd v1.5.5.
- `TrainDict`, `TrainDictCover`, `TrainDictFastCover` and `CoverParams`
  are extensions: C's dictionary trainers (`ZDICT_trainFromBuffer`, COVER
  and fastCover), byte-identical to C v1.5.7, parameters included.
- `WithEncoderZstdLevel(n)` is an extension: it runs C compression level
  `n` (1 to 22) directly instead of one of the four `EncoderLevel`s, with
  C's output at that level, including C's long-distance matching, which C
  turns on by itself for levels 16 to 22 with a window of 128 MiB or more
  (level 22 above 64 MiB or for an unknown size, or levels 16 to 21 with a
  `WithWindowSize` of 128 MiB or more).
- `EncoderLevelFromZstd` maps a zstd level to the highest `EncoderLevel`
  whose C level (1, 3, 7, 11) does not exceed it.

## DEFLATE, gzip and zlib

Packages `flate`, `gzip` and `zlib` are a Go port of
[libdeflate](https://github.com/ebiggers/libdeflate) v1.26 (no cgo; amd64
assembly for the hot loops, see below). Each package has two APIs:

- **Streaming, a drop-in for the standard library's `compress/flate`,
  `compress/gzip` and `compress/zlib`**: `NewWriter`, `NewWriterLevel`
  (gzip, zlib), `NewWriterDict` / `NewWriterLevelDict`, `Flush`, `Reset`,
  `HuffmanOnly`, gzip `Header` fields; `NewReader`, `NewReaderDict`,
  `Resetter`, `Multistream`, and the standard library's error types.
  `scripts/apicheck.sh` compares the exported API with the standard
  library's; the extra identifiers are listed in `api/stdlib-*-delta.txt`.
  C has no streaming API, so both sides are new design around the port:
  the `Writer` compresses 1 MiB chunks with 32 KiB of history, and its
  output is byte-identical to libdeflate only when at most 1 MiB is
  written and `Flush` is never called; the `Reader` runs libdeflate's
  decoder and suspends at symbol boundaries. Details in the `flate`
  package documentation.
- **Whole-buffer, libdeflate's own API**, described below.

The whole-buffer API:

- `NewCompressor(level)` with levels -1..12: `NoCompression` (0),
  `BestSpeed` (1) .. `BestCompression` (9), `DefaultCompression` (-1 =
  level 6), and the extensions `Level10`..`Level12` (libdeflate's
  near-optimal parsing). `Compress(dst, src)` into a caller buffer
  (`ErrShortBuffer` if too small; `CompressBound` is always enough) and
  `AppendCompress`. The output is byte-identical to libdeflate's at the
  same level (gzip: one member, no name, MTIME 0, OS 255; zlib: no
  dictionary).
- `NewDecompressor()`: `Decompress(dst, src)` needs the exact
  decompressed size (libdeflate semantics: `ErrShortOutput` /
  `ErrInsufficientSpace` otherwise); `DecompressEx` accepts a larger
  buffer and reports the input and output sizes; `AppendDecompress`
  handles unknown sizes, bounded by `SetMaxOutput` (1 GiB by default)
  against decompression bombs. gzip decodes the first member only; zlib
  rejects preset dictionaries. Inputs are accepted and rejected exactly as
  libdeflate does (differential tests against the C library).
- No allocation per call with reused instances, except when an
  `AppendCompress` / `AppendDecompress` dst lacks the capacity (pool them:
  a level 6 compressor holds about 660 KiB, plus 448 KiB
  allocated by its first call with more than 2560 bytes at levels 5..9 on amd64 and 7..9 on arm64,
  levels 10..12 about 8.6 MiB,
  plus about 165 KiB once `SetSkipIncompressibleMode(SkipSafe)` has been turned on (about
  50 KiB for `SkipFast`), kept
  and reused if it is turned off and on again, a decompressor 13 KiB); instances are not safe for concurrent use. A
  zero `Compressor` is not usable (use `NewCompressor`); a zero
  `Decompressor` is.
- dst must not overlap src (for the `Append` forms: the whole capacity of
  dst); in-place use silently gives bad output or `ErrBadData`.
  `AppendDecompress` allocates its `sizeHint` up front, so do not pass an
  untrusted hint (e.g. a gzip ISIZE) without lowering `SetMaxOutput`.
- The error values are shared by the three packages
  (`gzip.ErrBadData == flate.ErrBadData`).

`HuffmanOnly` (-2) is accepted by the streaming `Writer` only; it has no
libdeflate counterpart, so its output is not compared with libdeflate's.

**Opt-in: ready-made Huffman codes.** For every block the compressor counts
the symbols and builds Huffman codes, which on a few KiB takes about as long
as the rest of level 1. Two options of the level 1 `Compressor` and `Writer`
(all three packages; off by default) reuse codes instead, for inputs of
512 bytes to 64 KiB:

- `SetHuffmanTable(t)`: codes trained beforehand on samples of your data with
  `flate.TrainHuffmanTable(samples)`. `MarshalBinary` / `UnmarshalBinary` save
  and load them (170 bytes). The output depends on the input and the table only.
- `SetAdaptiveHuffman(true)`: codes learnt from the recent inputs, without
  samples. The output then depends on the earlier inputs, and reveals roughly
  how often each byte value occurs in them.

A block that the codes do not suit gets its own, as without the option. Any
DEFLATE decoder reads the output. Compared with `SetSmallInputTuning` alone
(EPYC 9454P, fastest of 15 runs; JSON API requests by size, the others 120
inputs each of 630 bytes to 32 KiB, half of the files used for training):

| Data | Trained: speed | size | Adaptive: speed | size |
|---|---|---|---|---|
| JSON, 1-2 KB | 2.5x | +7.4% | 2.0x | +8.2% |
| JSON, 2-4 KB | 2.3x | +5.3% | 2.1x | +5.2% |
| JSON, 4-8 KB | 1.7x | +3.9% | 1.5x | +5.0% |
| JSON, 8-16 KB | 1.4x | +3.0% | 1.4x | +1.6% |
| JSON, 16-64 KB | 1.4x | +2.6% | 1.3x | +3.3% |
| HTML | 1.2x | +3.7% | 1.2x | +5.4% |
| Go source | 1.1x | +3.1% | 1.2x | +5.6% |
| Manual pages | 1.2x | +3.6% | 1.2x | +4.2% |
| SVG | 1.2x | +4.7% | 1.1x | +2.6% |
| Machine code | 1.25x | +2.4% | 1.2x | +2.6% |
| All of them mixed | 1.1x | +5.2% | 0.96x | +0.1% |
| Random bytes | 1.0x | 0 | 1.0x | 0 |

Single inputs can come out much larger than that (up to 48% in these tests,
83% with one table for the mixed data). A table trained on other data than it
is used for gains less and costs more (up to 12% in size), or, if no block
suits it, costs up to 20% in time.

**Opt-in: skipping incompressible data.** libdeflate runs its full match
search on random or already-compressed data (JPEG, PNG, video, zip, gzip,
xz, zstd) and then writes stored blocks anyway, so such input compresses at
about 110-200 MB/s at level 6. `SetSkipIncompressibleMode(flate.SkipSafe)` on a `Compressor`
or `Writer` (all three packages; off by default) adds a cheap estimate at
each block (byte histograms and a sampled count of LZ77 repeats) and writes
the data it deems incompressible as stored blocks without the search:
several times faster on such data (random bytes at level 6: 7x at 1 MiB,
3x at 64 KiB; at 4 KiB no gain and no cost).
On already-compressed files the size stayed within 0.04% of libdeflate's
(JPEG, PNG, gzip, zip, xz, zstd, random bytes). On data that mixes
compressible and incompressible parts, each skipped run moves the block
boundaries around it: up to about 650 bytes per run in our tests, 0.6% at
most on small (70-200 KB) text/random mixes; typically a fraction of that.
On data with no incompressible run (all of the generated test corpus'
compressible cases and all 12 Silesia files at levels 1 and 6) the output is
byte-identical either way; where it does skip, the output can differ from
libdeflate's in and around the skipped ranges. Leave it off when you need
libdeflate's exact bytes.

`SetSkipIncompressibleMode(flate.SkipFast)` picks a cheaper estimate: a
byte histogram of 512 bytes spread over each 64 KiB and a sparse match
search, as klauspost/compress's fast levels do, so random or
already-compressed data costs about as much as copying it out. Against
klauspost/compress at the same level (gzip, one core, AMD EPYC 9454P), on
random bytes and gzip output of 4 KiB to 16 MiB it is 0.8-3.0x as fast at
levels 1-6 (below 1.0x only at level 1 on 4 KiB; up to 47x where klauspost
does not skip the data) and 4-20x at
levels 7-9, which do not skip in klauspost; on JPEG data of 64 KiB to
16 MiB, 1.0-43x. Its output is the same size as klauspost's there (stored,
100% of the input). The price is size on two kinds of data, which it
stores where `SkipSafe` compresses them:
random-looking data with repeats spread thinly over it (more of it at
levels 1-3, which search like klauspost's levels 1-3; from level 4 on the
search is denser and its output stays within a few points of
klauspost's), and data that is only a little compressible (JPEG: 0.5-2%
larger; gzip output: 0.1-0.15%). Compressible data is compressed as with
`SkipSafe`.

### Assembly

On amd64 (unless built with `-tags noasm` or `purego`) assembly replaces
the Go code of the decoder's fast loop (only on CPUs with BMI2 and SSSE3,
as libdeflate's own BMI2 decoder; other CPUs run the Go loop), the level 1
loop, the greedy / lazy / lazy2 loops of levels 2..9 with the hash-chain
match finder, the sequence writer of the block flush, the match finder's
table init / rebase (SSE2), and, for the near-optimal levels 10..12, the
binary-tree match finding loop (`btMatchLoopAsm`) and the backward
min-cost-path pass (`minCostPathAsm`; on CPUs with AVX2 `minCostPathAVX2`,
which costs 8 match lengths at a time), and with `SetSmallInputTuning` the
searches of levels 1 to 6, and Adler-32 (AVX2). The rest of levels 10..12
is Go only; CRC-32 is `hash/crc32`. Each routine has a fuzz
target comparing it with the Go code. On arm64 assembly runs the decoder's
fast loop, the level 1 loop, the greedy / lazy / lazy2 loops of levels 2..9
with the hash-chain match finder, the match finder's table init / rebase
(NEON), the binary-tree match finding loop and the min-cost-path pass of
levels 10..12, and with `SetSmallInputTuning` the searches of levels 1 to
6; the block flush is Go there. Every other architecture runs pure Go.

### Speed

See [BENCHMARKS.md](BENCHMARKS.md#deflate-gzip-and-zlib).

### Tests

The tests compare against libdeflate v1.26 run as a C subprocess
(`ref/fetch.sh`, then `make -C ref/ldref`). The full suite is heavy (whole
Silesia files and `silesia.tar` blocks at every level, against C), so run
it through `scripts/deflate-test.sh`, which serialises runs with `flock`
and caps each one with `systemd-run` (6G `MemoryMax`, no swap,
`GOMEMLIMIT` 4GiB by default):

    scripts/deflate-groups.sh -v -run FILE...      # quick tier: the tests of the changed files
    scripts/deflate-test.sh -t quick               # whole internal/deflate package, -short
    scripts/deflate-test.sh -t full -a on,off,nobmi2 lazy nopt rest equiv dec other
    scripts/deflate-test.sh -t full noasm flate gzip zlib creftest

On one 20-thread laptop a full-tier pass of internal/deflate takes about
21 to 25 minutes per assembly mode. CI splits internal/deflate into those six
partitions (`scripts/deflate-groups.sh -regex`), each a matrix job on amd64
and arm64 (default build, then `-tags noasm`), plus jobs for the other
packages and for 386 / race `-short`. A pull request runs only the groups
of the codecs it changes (`scripts/ci-groups.sh`). Details:
[scripts/README-deflate-tests.md](scripts/README-deflate-tests.md).

## LZ4

Package `lz4` is a port of [lz4](https://github.com/lz4/lz4) v1.11.1
(`lz4.c`, `lz4hc.c`, `lz4frame.c`): the block format, the fast compressor,
the high compression levels 2 to 12 and the frame format. Every compressor
produces C's bytes for the same calls in the same order; the decoders accept
and reject what C accepts and rejects, with C's error class.

**Blocks** (C's API, with `dst` as a buffer whose length is the capacity):

- `CompressFast(dst, src, acceleration)` / `CompressDefault` /
  `CompressDestSize` (`LZ4_compress_fast`, `_default`, `_destSize`), and
  `CompressHC(dst, src, level)` / `CompressHCDestSize` (`LZ4_compress_HC`,
  levels 2 to 12: LZ4MID at 2, hash chains at 3 to 9, the optimal parser at
  10 to 12). `CompressBound(n)` bytes are always enough; otherwise 0 means
  the block did not fit.
- `Stream` (`LZ4_stream_t`) and `StreamHC` (`LZ4_streamHC_t`): independent
  blocks that reuse the tables (`CompressFast`, `Compress`), streaming with
  `CompressFastContinue` / `CompressContinue` (prefix and external
  dictionary modes), `LoadDict`, `LoadDictSlow`, `AttachDictionary`,
  `SaveDict`, `FavorDecompressionSpeed`.
- `DecompressSafe`, `DecompressSafePartial` and the `UsingDict` variants
  return `ErrCorrupt`, `ErrDstTooSmall` or `ErrOffset` (C's -1, -2, -3).

C chooses between its prefix and external-dictionary modes by comparing
pointers. Here an input continues the history only when both are parts of
one slice (the history's capacity reaches the input); two separate
allocations that happen to be adjacent are compressed as an external
dictionary, where C would use the prefix. Both are valid; only the bytes
differ from C's in that case.

**Frames** (`lz4frame.c`):

- `CompressFrame` / `AppendFrame` / `CompressFrameUsingCDict`
  (`LZ4F_compressFrame`), `FrameCompressor` (`LZ4F_compressBegin`, `Update`,
  `Flush`, `End`) and `Writer` (an `io.WriteCloser`: each `Write` is one
  `LZ4F_compressUpdate`, so the frame is C's for the same sequence of writes
  and flushes). `Preferences` has C's fields: level, block size ID, linked or
  independent blocks, block and content checksums, content size, dictionary
  ID, `AutoFlush`, `FavorDecSpeed`, `NbWorkers`; `NewCDict`, `WithDict`,
  `WithCDict` for dictionaries, `WriteUncompressed` for uncompressed blocks,
  `UpdateStable` for input that stays until the next flush.
- Multi-threaded frames (C's `nbWorkers`, `lz4 -T#`): with
  `Preferences.NbWorkers` (or `WithConcurrency(n)` on a `Writer`) the
  content is cut into jobs at fixed positions (1 MB, or one block when
  larger, restarting at each flush), compressed by up to `NbWorkers`
  goroutines and emitted in order. The frame depends only on the content
  and the flush points, never on the number of workers or the scheduling:
  with independent blocks it is the single-threaded frame, with linked
  blocks it is C's multi-threaded frame (each job restarts with the
  previous 64 KB as dictionary). Output lags behind input: `Flush` and
  `Close`/`End` emit the jobs in flight; with `FrameCompressor`,
  `CompressBoundFrame` counts them (C emits them over several calls
  instead).
- `AppendDecompressFrame(dst, src, dict)` and `Reader` (`io.Reader`,
  `io.WriterTo`) decode concatenated frames and skip skippable frames, with
  C's header checks, checksums and error classes (`ErrFrameType`,
  `ErrHeaderChecksum`, `ErrBlockChecksum`, `ErrContentChecksum`,
  `ErrFrameSize`, `ErrDecompressionFailed`, `io.ErrUnexpectedEOF` for a
  truncated frame, ...).

Usage:

    dst := make([]byte, lz4.CompressBound(len(src)))
    n := lz4.CompressFast(dst, src, 1)
    out := make([]byte, len(src))
    m, err := lz4.DecompressSafe(out, dst[:n])

    w := lz4.NewWriter(f, lz4.WithLevel(9))
    io.Copy(w, r)
    w.Close()

    content, err := lz4.AppendDecompressFrame(nil, frame, nil)

Not ported: `LZ4_decompress_fast` (unsafe by design), the streaming block decoder
(`LZ4_decompress_safe_continue`; the frame decoders cover streams), the
legacy frame format of the `lz4` command, and the `lz4file.h` API.

### Safety

The decoder files (`lz4_decompress*.go`, `lz4frame_decompress*.go`) import
no `unsafe` and call no `recover` (`scripts/decodercheck.sh`); malformed
input returns an error, never a panic or an out-of-bounds access. The
decoder's assembly has a `// BOUNDS:` proof and a fuzz target comparing it
with the Go loop. `FuzzDecompress` and `FuzzDecompressFrame` compare every
result with C's decoders.

### Assembly

On amd64 (unless built with `-tags noasm` or `purego`) assembly runs the
decoder's fast loop (C's `LZ4_FAST_DEC_LOOP` part, without external
dictionary; linked frames decode with the history in the output, in
prefix mode), the fast compressor's main loop (one-shot with byU16 and
byU32 tables, the streaming prefix and external-dictionary modes with C's
resume-in-prefix split, the attached dictionary (`dictCtx`) of small
blocks, and `destSize`; limited or unlimited output), the LZ4MID main loop
of level 2, and the whole parsers of levels 3 to 12:
`LZ4HC_compress_hashChain` (levels 3 to 9) and
`LZ4HC_compress_optimal` (10 to 12), with the match search (table
insertion, candidate loop, pattern analysis, `chainSwap`) and the price
updates in the same routine. The LZ4MID loop and the parsers cover every
mode of C's: a prefix alone, an external dictionary (linked blocks, and
CDict frames, whose dictionary state C copies into the stream), an
attached dictionary (`dictCtx`: blocks below `dictCopyMin`, and LZ4MID
with any CDict), `favorDecSpeed`, and `destSize` (the assembly stops at
the sequence that does not fit, which Go encodes as C does). Each mode is
a separate routine assembled from one source (`#ifdef` variants), so the
prefix-only loops keep their instruction stream. Each falls back to Go
where C's code takes a path the assembly does not cover, and each has a
fuzz target comparing it with the Go code.
Baseline instructions only (SSE2; no BMI2 or AVX2 needed): 16-byte match
compares measured slower than 8-byte ones on the short matches that
dominate, except in LZ4MID's count past the first 8 bytes.
On arm64 assembly runs the decoder's fast loop, the fast compressor's
main loop (one-shot, the streaming prefix mode with its resume and
`destSize`; external and attached dictionaries run the Go loop), the LZ4MID
loop without dictionary, the candidate loop of the hash chain search, and
the whole hash chain and optimal parsers for a prefix without dictionary and
without `favorDecSpeed` (the other modes run the Go parsers with the
assembly candidate loop). The other architectures run the Go code.

### Speed

See [BENCHMARKS.md](BENCHMARKS.md#lz4).

### Tests

The tests compare against lz4 v1.11.1 run as a C subprocess
(`ref/fetch.sh`, then `make -C ref/lz4ref`): every encoder on the creftest
inputs and the Silesia corpus (the fast compressor at several accelerations
and with reused tables, every HC level 0 to 13 with and without
`favorDecSpeed`, streaming in prefix, external-dictionary and saved-history
layouts with loaded, slow-loaded and attached dictionaries, limited
capacities and `destSize`), frames for 64 preference sets and plans of
writes, flushes and uncompressed writes with raw and digested dictionaries,
multi-threaded frames (1, 3 and 8 workers, one-shot, `Writer` and
`UpdateStable`, against C's frames with `nbWorkers`), and the decoders on
valid, truncated and mutated blocks and frames. Fuzz targets compare the
assembly with the Go code in every compression mode (`FuzzHCDictAsmEquiv`,
`FuzzFastDictAsmEquiv` and the others), the multi-threaded frames across
worker counts (`FuzzFrameMT`), and the decoders and encoders with C's;
the concurrent paths run under the race detector. `go test -short ./lz4`
runs a subset; the full run takes about 40 minutes.

## Credits

- `zstd` is a port of [zstd](https://github.com/facebook/zstd) v1.5.7, by
  Yann Collet and the zstd contributors (Copyright Meta Platforms, Inc. and
  affiliates; BSD 3-Clause, see [LICENSE](LICENSE)).
- `flate`, `gzip` and `zlib` are a port of
  [libdeflate](https://github.com/ebiggers/libdeflate) v1.26, by Eric
  Biggers and the libdeflate contributors (MIT, see
  [internal/deflate/NOTICE](internal/deflate/NOTICE)).
- `lz4` is a port of [lz4](https://github.com/lz4/lz4) v1.11.1 (`lz4.c`,
  `lz4hc.c`, `lz4frame.c`), by Yann Collet and the lz4 contributors (BSD
  2-Clause, see [lz4/NOTICE](lz4/NOTICE)); no code from pierrec/lz4 is used.
- The `zstd` API follows
  [klauspost/compress/zstd](https://github.com/klauspost/compress) so that it
  can replace it; no code from that project is used.
