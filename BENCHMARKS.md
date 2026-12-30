# Benchmarks

Speed of fastcompress against the C library each package ports and the
other Go libraries for the same format. Single-threaded, one core, the
[Silesia corpus](https://sun.aei.polsl.pl/~sdeor/index.php?page=silesia).
The [README](README.md) has the summary.

## Overview

![Every library's speed against fastcompress](bench/img/headline.svg)

All bars are a percentage of fastcompress's speed: compression at the same
output size (C's output is ours; the other Go libraries at the same
compression ratio, from every level), decompression on the same data.

![Speed against the C library each package ports](bench/img/overview.svg)

- **About C's speed, with C's exact output.** Over every
  benchmark row, our zstd compresses at **104.9%** and decompresses at
  **101.1%** of C zstd's speed; DEFLATE at **126.2%** and **101.2%** of
  libdeflate's (decompression over levels 1 to 9, as the chart; 101.2% with
  level 12); LZ4 at **106%** and **101%** of C lz4's.
- **Decompression against the other Go libraries** (every library decodes
  the same C-made data, so the bars compare like with like): we decode
  DEFLATE about **4.4x as fast as Go's `compress/flate`** and **3.4x as fast
  as klauspost**, zstd **1.2x as fast as klauspost**, and LZ4 **1.2x as fast
  as pierrec/lz4**.
- **Compression against the other Go libraries: faster at the same output
  size at every level but two: klauspost's DEFLATE levels 1 and 2 are as
  fast as our fastest default level, for larger output.** Their level N is
  not C's level N (most do less work and write larger output), so the chart below compares speed at the
  same compression ratio, across every level of every library. At the same
  ratio we compress **1.5x to 2.6x as fast as klauspost** (zstd), **1.0x to
  7.0x as fast as klauspost** and **1.2x to 8.1x as fast as Go's
  `compress/flate`** (DEFLATE), and **1.4x to 2.0x as fast as pierrec/lz4**
  (LZ4). At klauspost's DEFLATE levels 1 and 2 (v1.20.5) our level 1
  runs at 0.99x and 1.00x of their speed (0.98x to 1.04x over five runs),
  and their output is 9% and 6% larger. The opt-in
  [`SetSmallInputTuning`](#deflate-gzip-and-zlib) is faster than klauspost at
  levels 1 and 2 as well.

![Compression speed against ratio, every level of every library](bench/img/frontier.svg)

Single-threaded, Silesia corpus, on one core of an AMD EPYC 9454P (a
shared server). The tables are the median of five interleaved
runs, as geometric means over every file, block size and level: zstd and
LZ4 measured on 2026-12-23, DEFLATE decompression on 2026-12-23 and
2026-12-24, DEFLATE compression on 2026-12-25. klauspost/compress was
measured again as v1.20.5 on 2026-12-29, in five runs interleaved with C and
ours; its columns are its share of C's speed in those runs (in which our
own share was within 1.5 points of the figures here at every level, but for
DEFLATE compression at levels 1 and 9, 2.3 and 2.4 points lower). The speed-against-ratio
figures are one input per codec at every
level: zstd and DEFLATE the fastest of five interleaved runs on 2026-12-29,
LZ4 the fastest of three (`bench/sweep.sh`, 2026-12-25). Treat
differences of a few percent as noise. The per-codec sections below have
every row; the charts come from `bench/plot.py` and were redrawn from
these numbers on 2026-12-29.

<table>
<tr><th></th><th>compression: speed against ratio</th><th>decompression: % of C</th></tr>
<tr><td><b>zstd</b></td>
<td><a href="#zstd"><img src="bench/img/zstd-compress.svg" alt="zstd compression"></a></td>
<td><a href="#zstd"><img src="bench/img/zstd-decompress.svg" alt="zstd decompression"></a></td></tr>
<tr><td><b>DEFLATE</b></td>
<td><a href="#deflate-gzip-and-zlib"><img src="bench/img/deflate-compress.svg" alt="DEFLATE compression"></a></td>
<td><a href="#deflate-gzip-and-zlib"><img src="bench/img/deflate-decompress.svg" alt="DEFLATE decompression"></a></td></tr>
<tr><td><b>LZ4</b></td>
<td><a href="#compared-with-pierreclz4"><img src="bench/img/lz4-compress.svg" alt="LZ4 compression"></a></td>
<td><a href="#compared-with-pierreclz4"><img src="bench/img/lz4-decompress.svg" alt="LZ4 decompression"></a></td></tr>
</table>

In the compression charts, **up and to the right is better** (faster and
smaller). Levels are each library's own, so speed alone would not be a fair
comparison.

## By level

### zstd by level

Against C zstd v1.5.7 and klauspost/compress/zstd v1.20.5 (16
Silesia rows per level; [details](#zstd)):

| level | compression: ours / klauspost | ratio: C and ours / klauspost | decompression: ours / klauspost |
|---|---|---|---|
| 1 | 104.3% / 72.4% | 2.877 / 2.844 | 100.1% / 83.0% |
| 3 | 105.2% / 77.4% | 3.146 / 3.087 | 101.4% / 85.8% |
| 7 | 102.2% / 156.5% | 3.453 / 3.236 | 101.5% / 85.9% |
| 11 | 108.0% / 81.8% | 3.591 / 3.483 | 101.4% / 86.8% |
| **all** | **104.9%** / 92.1% | 3.255 / 3.154 | **101.1%** / 85.4% |

### DEFLATE by level

Against libdeflate v1.26, Go's `compress/flate` and
klauspost/compress/flate v1.20.5 (15 Silesia rows per level; the Go
libraries have no levels 10 to 12; [details](#deflate-gzip-and-zlib)):

| level | compression: ours / `compress/flate` / klauspost | ratio: libdeflate and ours / the other two | decompression: ours / `compress/flate` / klauspost |
|---|---|---|---|
| 1 | 106.8% / 88.6% / 109.1% | 2.810 / 2.592 | 101.6% / 22.9% / 30.4% |
| 3 | 109.6% / 108.1% / 133.1% | 2.950 / 2.755 | 101.5% / 22.2% / 29.3% |
| 6 | 119.9% / 106.7% / 133.4% | 3.097 / 2.973 | 101.0% / 23.0% / 29.9% |
| 9 | 149.7% / 54.7% / 65.5% | 3.147 / 3.095 | 100.5% / 23.4% / 31.2% |
| 12 | 152.3% / - / - | 3.253 / - | 101.1% / - / - |

### LZ4 by level

Against C lz4 v1.11.1 and pierrec/lz4/v4 v4.1.33 (frames of 4 MiB
blocks; the Silesia files but x-ray, which pierrec leaves almost
uncompressed; pierrec's levels mapped as described in
[its comparison](#compared-with-pierreclz4)):

| level | compression: ours / pierrec | ratio: C and ours / pierrec | decompression: ours / pierrec |
|---|---|---|---|
| 1 | 101.0% / 56.1% | 2.195 / 2.356 | 103.3% / 83.3% |
| 2 | 107.6% / - | 2.518 / - | 103.6% / 87.9% |
| 9 | 108.5% / 126.6% | 2.941 / 2.799 | 103.0% / 86.2% |
| 12 | 104.7% / 194.8% | 2.973 / 2.802 | 103.3% / 86.7% |

## zstd


Single-threaded speed against C `zstd` v1.5.7 (`zstd -b -T1`) and
[klauspost/compress/zstd](https://github.com/klauspost/compress) v1.20.5,
over the Silesia corpus: the 12 files whole, plus `silesia.tar` in
independent 16 KiB, 128 KiB, 1 MiB and 4 MiB blocks (16 rows per level).
Checksums are off, and each cell is the median of five interleaved runs
of `bench/compare.sh -k`, measured on 2026-12-23, klauspost on 2026-12-29 (one `-n 1` pass over every
row per round, so the runs of a row are spread over the whole
measurement). Treat differences of a few percent as noise.

![zstd compression: speed vs ratio](bench/img/zstd-compress.svg)

**Compression.** **Our output is byte-identical to C's**, so speed is the only
difference between the two. klauspost produces different output: its named
levels are its own and do not match C's, so the chart plots speed against
compression ratio instead of speed alone. A point further up and to the
right is better.

| level | ours, % of C's speed (geomean) | ours, lowest row | klauspost, % of C's speed | ratio, C and ours | ratio, klauspost |
|---|---|---|---|---|---|
| 1 | 104.3% | 99.8% (x-ray) | 72.4% | 2.877 | 2.844 |
| 3 | 105.2% | 102.7% (`silesia.tar`, 128 KiB blocks) | 77.4% | 3.146 | 3.087 |
| 7 | 102.2% | 100.2% (x-ray) | 156.5% | 3.453 | 3.236 |
| 11 | 108.0% | 101.0% (`silesia.tar`, 128 KiB blocks) | 81.8% | 3.591 | 3.483 |
| **all** | **104.9%** | | 92.1% | 3.255 | 3.154 |

Ratios are geometric means over the 16 rows of each level. klauspost's
`SpeedBetterCompression` (level 7) is faster than C's level 7 because it
compresses less (6.3% below C's ratio); its other levels are 18-28% slower
than C and compress 1-3% less.

![zstd decompression: % of C](bench/img/zstd-decompress.svg)

**Decompression.** Every library decodes the same frames (ours, which are
C's), so the bars compare like with like. Geometric mean of the
percentage of C's speed:

| level | ours | klauspost |
|---|---|---|
| 1 | 100.1% | 83.0% |
| 3 | 101.4% | 85.8% |
| 7 | 101.5% | 85.9% |
| 11 | 101.4% | 86.8% |
| **all** | **101.1%** | 85.4% |

The lowest rows are mr at level 1 (95.0%), `silesia.tar` in 16 KiB blocks
at level 1 (96.2%) and x-ray at level 1 (96.3%); every other row is 98.1%
to 104.0%. The rows far from the rest in the previous run (`silesia.tar`
in 4 MiB blocks at level 11, in 1 MiB blocks at level 3, x-ray at level 7,
and `silesia.tar` in 16 KiB blocks at levels 1 and 7, then 66-74% and about
151%) measure 103.1%, 103.2%, 100.6%, 96.2% and 98.4%. klauspost falls to
61-67% of C on the 128 KiB and 16 KiB rows.

**Columns of 8-byte integers.** Sorted or slowly changing `uint64` columns
compress to sequences of about one literal and a short match at offset 8.
The match's load then waits for the literal store before it (C has the same
stall); the amd64 sequence loop loads such a match first. Generated columns
of 8 MiB (little-endian `uint64`) in independent 1 MiB blocks, the same
method (`bench/compare.sh -mode d -k`, median of five interleaved runs on
2026-12-25, klauspost on 2026-12-29), as percentages of C's speed:

| column | ratio at level 3 | level 1: ours / klauspost | level 3: ours / klauspost |
|---|---|---|---|
| timestamps in seconds, steps of 1 or 2 | 7.88 | 138.7% / 91.1% | 138.6% / 91.4% |
| ids growing by 0 to 15 | 7.55 | 132.9% / 91.5% | 133.4% / 91.2% |
| timestamps in milliseconds, 0 to 2 s apart | 3.87 | 138.2% / 90.7% | 138.5% / 91.2% |
| random ids below 10^6 | 2.41 | 106.6% / 92.2% | 105.1% / 93.3% |
| 16-byte rows: a counter and a small random value | 3.52 | 105.6% / 98.7% | 108.4% / 89.9% |

C decodes the first three at 940 to 985 MB/s and we at about 1300 MB/s. The
last two do not have that sequence shape and stay near the Silesia figures.

**Higher levels (13 to 22).** Ported from C as well (btultra, btultra2, the
post-block splitter and long-distance matching), reached with
`WithEncoderZstdLevel`; the output is C's. Speed as a percentage of C's, on
four inputs (xml, dickens, ooffice and `silesia.tar` in 1 MiB blocks):

| level | compression | decompression |
|---|---|---|
| 13 | 95-100% | 100-105% |
| 16 | 103-112% | 101-104% |
| 19 | 87-114% | 101-105% |
| 22 | 97-132% | 102-105% |

Expect other CPUs to give different numbers. The decompression chart is
drawn from the `bench/compare.sh` output by `bench/plot.py`. The compression chart has every level of each library
(`bench/sweep.sh`, `bench/plot.py frontier`); its labels give our speed at
the same ratio divided by theirs.

**arm64.** On an arm64 server core (the same method on dickens, mozilla,
ooffice, xml and x-ray whole, C built from source with gcc -O2), compression
is 88.7% of C's speed at level 1, 88.9% at 3, 89.1% at 7, 92.3% at 11 and
87.4% at 19 (geomean; rows 81-99%), decompression 99.9%, 98.3%, 93.3%,
92.0% and 92.9%. Most of the remaining gap at levels 1 to 7 is in the match
finders and the sequence encoder, which are in arm64 assembly already; the
optimal parser is Go there (amd64 has it in assembly for levels 16 and 17),
with the binary-tree match finder in assembly. C's own speed varied by up to
about 8% between runs on that machine.

## DEFLATE, gzip and zlib


Single-threaded speed of raw DEFLATE against libdeflate v1.26 (built as it
ships, with its BMI2 decoder and SIMD paths on), Go's `compress/flate` and
[klauspost/compress/flate](https://github.com/klauspost/compress) v1.20.5,
over the Silesia corpus: the 12 files whole, plus `silesia.tar` in
independent 16 KiB, 128 KiB and 1 MiB blocks (15 rows per level). Each cell
is the median of five interleaved runs of `bench/gzip/compare.sh` (one
`-n 1` pass over every row per round; compression and decompression from
separate runs): compression measured on 2026-12-25 (three rounds on one
core, two on another), decompression on 2026-12-23 and 2026-12-24,
klauspost on 2026-12-29 (interleaved with libdeflate and ours); amd64
assembly on. One row is the exception: at level 1 on `osdb` two of the five
rounds were disturbed (their median put us at 98.6% of libdeflate), so that
row is from five interleaved runs of all four libraries on 2026-12-28, on
the same cores and with the same binaries (104.7%).
Treat differences of a few percent as noise. The Go standard
library and klauspost have no levels 10 to 12.

![DEFLATE compression: speed vs ratio](bench/img/deflate-compress.svg)

**Compression.** **Our output is byte-identical to libdeflate's at every
level** (all 75 rows), so speed is the only difference between the two. The
Go standard library and klauspost produce other output (2-9% larger than
libdeflate's at the same level number), so the chart plots speed against
compression ratio. A point further up and to the right is better.
These numbers are with `SetSkipIncompressibleMode` at `SkipOff` (the default). Turned
on, it stores data it estimates to be incompressible (random or
already-compressed) without libdeflate's match search: much faster on such
data, at nearly the same size, with output that differs from libdeflate's
only around those ranges (see the README).

| level | ours, % of libdeflate's speed (geomean) | ours, lowest row | Go `compress/flate`, % of libdeflate | klauspost, % of libdeflate | ratio, libdeflate and ours | ratio, `compress/flate` and klauspost |
|---|---|---|---|---|---|---|
| 1 | 106.8% | 103.4% (reymont) | 88.6% | 109.1% | 2.810 | 2.592 |
| 3 | 109.6% | 103.2% (x-ray) | 108.1% | 133.1% | 2.950 | 2.755 |
| 6 | 119.9% | 103.0% (x-ray) | 106.7% | 133.4% | 3.097 | 2.973 |
| 9 | 149.7% | 105.9% (x-ray) | 54.7% | 65.5% | 3.147 | 3.095 |
| 12 | 152.3% | 108.9% (x-ray) | - | - | 3.253 | - |

Ratios are geometric means over the 15 rows of each level. Go 1.27's
`compress/flate` and klauspost produce nearly the same compressed size (the
ratios differ by at most 0.001 on all 60 rows), so they share a ratio column; klauspost is the faster of the two. At levels 3 and 6 both
are faster than libdeflate and compress 4-7% less.

![DEFLATE decompression: % of libdeflate](bench/img/deflate-decompress.svg)

**Decompression.** Every library decodes the same libdeflate streams, so
the bars compare like with like. Geometric mean of the percentage of
libdeflate's speed:

| level | ours | Go `compress/flate` | klauspost |
|---|---|---|---|
| 1 | 101.6% | 22.9% | 30.4% |
| 3 | 101.5% | 22.2% | 29.3% |
| 6 | 101.0% | 23.0% | 29.9% |
| 9 | 100.5% | 23.4% | 31.2% |
| 12 | 101.1% | - | - |

Our lowest decompression row is ooffice at level 3 (98.6%). **We decompress
about 4.4 times as fast as the Go standard library and 3.4 times as fast as
klauspost.**

Small blocks, as percentages of libdeflate's speed: `silesia.tar` in
independent 1, 4 and 16 KiB blocks, decoded one by one (the same method,
median of five interleaved runs on 2026-12-23 and 2026-12-24):

| block | level 1 | level 6 | level 9 |
|---|---|---|---|
| 1 KiB | 105.3% | 105.1% | 105.4% |
| 4 KiB | 102.4% | 102.2% | 102.1% |
| 16 KiB | 100.8% | 101.2% | 99.8% |

The decoder's margin against libdeflate depends on the CPU and on code
layout: the fast loop's alignment is tuned, and on another CPU the same
code measured 100.2-100.6% of libdeflate. The pure-Go build (`-tags noasm`)
is slower and is not measured here. The decompression chart is drawn from
the `bench/gzip/compare.sh` output by `bench/plot.py`. The compression chart has every level of each library
(`bench/sweep.sh`, `bench/plot.py frontier`); its labels give our speed at
the same ratio divided by theirs.

**Small inputs, `SetSmallInputTuning` (opt-in).** Levels 1 to 6 then run
searches of their own, in the style of klauspost's levels; the output is no
longer libdeflate's. `bench/smallinput` compresses many inputs one by one
(gzip, one reused compressor) against klauspost/compress/gzip at the same
level: Silesia in pieces of 4 KiB, 16 KiB, 64 KiB and 1 MiB (every file,
1.2 to 24 MB per size), 20 runs on 2026-12-25 (ten on each of two cores).
The server was under load, which only slows a run, so each speed is the
upper quartile of its 20 runs (plain medians give the same ratios within
0.01x this time; in the previous measurement they moved single cells by up
to 0.10x):

| level | speed against klauspost: 4 KiB / 16 KiB / 64 KiB / 1 MiB | output against klauspost | speed against no tuning | output against no tuning |
|---|---|---|---|---|
| 1 | 1.21x / 1.12x / 1.16x / 1.24x | 1.9-5.9% smaller | 1.14-1.35x | 2.7-6.9% larger |
| 2 | 1.50x / 1.44x / 1.26x / 1.24x | 1.5-3.1% smaller | 1.76-2.06x | 7.2-8.7% larger |
| 3 | 1.40x / 1.36x / 1.28x / 1.31x | 0.6% smaller to 1.1% larger | 1.47-1.73x | 6.5-8.2% larger |
| 4 | 1.40x / 1.35x / 1.39x / 1.33x | 0.7-2.2% smaller | 1.30-1.53x | 4.6-5.7% larger |
| 5 | 1.37x / 1.33x / 1.33x / 1.28x | 0.4-1.6% smaller | 1.37-1.52x | 4.7-5.5% larger |
| 6 | 1.32x / 1.33x / 1.32x / 1.35x | 1.0% smaller to 0.2% larger | 1.31-1.46x | 3.2-4.8% larger |

Streams, with the tuning on: dickens, xml, ooffice, osdb and x-ray, each
written whole through one reused `gzip.Writer` in pieces of 32 KiB, without
`Flush` and with one after every 256, 64 or 4 KiB, against
klauspost/compress/gzip v1.20.5 at the same level (`BenchmarkStream` in
`bench/smallinput`, median of five interleaved runs on 2026-12-29):

| level | speed against klauspost: no flush / 256 KiB / 64 KiB / 4 KiB | output against klauspost |
|---|---|---|
| 1 | 1.20x / 1.27x / 1.23x / 1.15x | -3.9% / -2.8% / -3.4% / -1.7% |
| 2 | 1.24x / 1.27x / 1.27x / 1.35x | -2.8% / -1.7% / -1.5% / +0.4% |
| 3 | 1.50x / 1.50x / 1.47x / 1.41x | +2.3% / +2.3% / +2.1% / +2.0% |
| 4 | 1.34x / 1.36x / 1.33x / 1.34x | -0.8% / -0.8% / -0.8% / -0.8% |
| 5 | 1.49x / 1.50x / 1.48x / 1.33x | +0.8% / +0.8% / +0.8% / +0.4% |
| 6 | 1.27x / 1.27x / 1.26x / 1.27x | -0.4% / -0.4% / -0.4% / -0.5% |

Streams flushed every 4 KiB, without the tuning (the default): a `Writer`
keeps the match finder's tables of levels 1 to 9 between flushes, where up to
v0.6.0 it inserted the last 32 KiB again after each one; the output is the
same. 2 MiB of each of the five files, otherwise as above (2026-12-30):

| level | speed against v0.6.0 | speed against klauspost (v0.6.0's) | output against klauspost |
|---|---|---|---|
| 1 | 2.6x | 1.06x (0.40x) | 6.5% smaller |
| 2 | 3.2x | 0.73x (0.23x) | 6.0% smaller |
| 3 | 3.0x | 0.83x (0.28x) | 4.7% smaller |
| 4 | 3.0x | 0.98x (0.32x) | 4.5% smaller |
| 5 | 2.7x | 1.00x (0.37x) | 3.8% smaller |
| 6 | 2.7x | 1.04x (0.38x) | 3.8% smaller |
| 7 | 2.4x | 1.27x (0.54x) | 2.3% smaller |
| 8 | 2.4x | 1.28x (0.53x) | 1.8% smaller |
| 9 | 2.2x | 1.81x (0.82x) | 1.5% smaller |

Without the tuning (the default; the output is libdeflate's), the same runs
against klauspost at the same level number:

| level | speed against klauspost: 4 KiB / 16 KiB / 64 KiB | output against klauspost: 4 KiB / 16 KiB / 64 KiB |
|---|---|---|
| 1 | 0.94x / 0.98x / 0.95x | 8.4% / 8.7% / 9.3% smaller |
| 2 | 0.85x / 0.70x / 0.67x | 9.6% / 9.9% / 10.2% smaller |
| 3 | 0.95x / 0.79x / 0.77x | 6.7% / 7.0% / 7.1% smaller |
| 4 | 1.08x / 0.91x / 0.90x | 5.1% / 6.8% / 6.3% smaller |
| 5 | 0.98x / 0.87x / 0.93x | 5.0% / 6.6% / 5.7% smaller |
| 6 | 1.00x / 0.91x / 0.92x | 4.0% / 4.4% / 4.7% smaller |
| 7 | 1.54x / 1.36x / 1.35x | 2.3% / 2.5% / 3.2% smaller |
| 8 | 1.44x / 1.26x / 1.28x | 2.2% / 2.4% / 2.9% smaller |
| 9 | 2.09x / 2.23x / 2.11x | 2.0% / 2.1% / 2.5% smaller |

At levels 1 to 6 the default is slower than klauspost's level of the same
number on small inputs (0.67x to 0.98x; on 4 KiB inputs levels 4 and 6 are
at 1.08x and 1.00x) and writes 4-10% less. At the same
output size it is faster: our level 1 writes about what klauspost's level 6
does at 4 and 16 KiB (0.1% less, 1.1% more) and its level 5 at 64 KiB (0.9%
more), at 1.5x, 1.9x and 1.8x the speed. The widest gap in one file is
x-ray at level 1 (0.20x to 0.40x; three shorter runs per file): klauspost
barely compresses it (to 92-96% of the input), we compress it to 76-81%.

`SetSkipIncompressibleMode(SkipFast)` on top of either mode (default levels
1 to 9, tuned levels 1 to 6, the same runs) neither gains nor costs speed
on these pieces: every level runs at 0.98x to 1.02x of the same mode
without it, at every size (noise). So does `SkipSafe` on the default levels
1 to 9 (0.99x to 1.00x). The output has the same size at 4, 16 and 64 KiB,
in every one of the 12 files too (levels 1 and 6). At 1 MiB the default
levels 1 to 6 write 0.03-0.25% more with `SkipFast` and the tuned levels
the same; with `SkipSafe` the size is the same at all four sizes. Both pay
on incompressible data.

**Incompressible data, `SetSkipIncompressibleMode` (opt-in).** The same
tool (gzip, one reused compressor, klauspost/compress/gzip at the same
level number) on inputs that compress badly or not at all, cut into pieces
of 4 KiB (256 pieces), 64 KiB (32) and 1 MiB (4, text 2): zstd output
(24 MiB of Silesia at level 19, built as below), gzip output (level 1, the
same 24 MiB),
random bytes with a 16-byte copy from up to 2000 bytes back in every 256,
base64 text of random bytes, dickens and random bytes in turns of 16 KiB,
and dickens alone. Median of 20 runs on 2026-12-25 (ten on each of two
cores, every row from the same runs; upper quartile and median agree
within 3% on every row). Speeds are MB/s of input. Random bytes were
measured too: same sizes as zstd output and speeds within 10% of it,
except klauspost's level 6 at 64 KiB (7110 against 4450 MB/s).

The zstd output is made with the zstd 1.5.7 CLI from two 1 MiB pieces of
each Silesia file, its first and its middle one, in this order:

```sh
# outside bench/corpus/silesia, whose files are all benchmark inputs
for f in dickens mozilla mr nci ooffice osdb reymont samba sao webster xml x-ray; do
  s=bench/corpus/silesia/$f
  head -c 1048576 $s
  tail -c +$((($(stat -c %s $s) - 1048576) / 2 + 1)) $s | head -c 1048576
done | zstd -19 -T1 > /dev/shm/silesia24.zst
# sha256 5625313340e94ce7ead17bfb62efa821bfb970c1a01c35d3a69b52c5a0ed9758
```

| input | size | level | klauspost | default | `SkipSafe` | `SkipFast` | `SkipFast` against default / klauspost | output, % of input: klauspost / default / `SkipSafe` / `SkipFast` |
|---|---|---|---|---|---|---|---|---|
| zstd output | 4 KiB | 1 | 5340 | 278 | 275 | 4190 | 15x / 0.78x | 100.60 / 100.60 / 100.60 / 100.60 |
| zstd output | 4 KiB | 6 | 1830 | 201 | 199 | 3640 | 18x / 1.99x | 100.60 / 100.60 / 100.60 / 100.60 |
| zstd output | 4 KiB | 9 | 113 | 201 | 198 | 1070 | 5.3x / 9.5x | 100.60 / 100.60 / 100.60 / 100.60 |
| zstd output | 64 KiB | 1 | 10100 | 177 | 384 | 14400 | 81x / 1.43x | 100.00 / 100.00 / 100.00 / 100.00 |
| zstd output | 64 KiB | 6 | 4450 | 122 | 383 | 9500 | 78x / 2.13x | 100.00 / 100.00 / 100.00 / 100.00 |
| zstd output | 64 KiB | 9 | 193 | 122 | 383 | 1210 | 9.9x / 6.3x | 100.00 / 100.00 / 100.00 / 100.00 |
| zstd output | 1 MiB | 1 | 9170 | 160 | 779 | 15500 | 97x / 1.69x | 100.00 / 100.00 / 100.00 / 100.00 |
| zstd output | 1 MiB | 6 | 5210 | 111 | 780 | 7110 | 64x / 1.36x | 100.00 / 100.00 / 100.00 / 100.00 |
| zstd output | 1 MiB | 9 | 203 | 111 | 779 | 1120 | 10x / 5.5x | 100.00 / 100.00 / 100.00 / 100.00 |
| gzip output | 4 KiB | 1 | 4690 | 273 | 278 | 3710 | 14x / 0.79x | 100.60 / 100.50 / 100.50 / 100.50 |
| gzip output | 4 KiB | 6 | 1670 | 200 | 201 | 3190 | 16x / 1.91x | 100.60 / 100.50 / 100.50 / 100.50 |
| gzip output | 4 KiB | 9 | 111 | 199 | 197 | 982 | 4.9x / 8.8x | 100.60 / 100.50 / 100.50 / 100.50 |
| gzip output | 64 KiB | 1 | 10100 | 172 | 258 | 14400 | 84x / 1.43x | 100.00 / 99.87 / 99.87 / 100.00 |
| gzip output | 64 KiB | 6 | 4440 | 120 | 219 | 5300 | 44x / 1.19x | 100.00 / 99.85 / 99.86 / 100.00 |
| gzip output | 64 KiB | 9 | 170 | 119 | 219 | 751 | 6.3x / 4.4x | 99.89 / 99.85 / 99.86 / 99.97 |
| gzip output | 1 MiB | 1 | 9160 | 154 | 237 | 15500 | 101x / 1.69x | 100.00 / 99.88 / 99.90 / 100.00 |
| gzip output | 1 MiB | 6 | 3560 | 108 | 198 | 5060 | 47x / 1.42x | 100.00 / 99.86 / 99.87 / 100.00 |
| gzip output | 1 MiB | 9 | 162 | 108 | 198 | 796 | 7.4x / 4.9x | 99.92 / 99.86 / 99.87 / 99.97 |
| random with sparse repeats | 4 KiB | 1 | 754 | 231 | 235 | 1710 | 7.4x / 2.27x | 100.60 / 97.72 / 97.72 / 100.30 |
| random with sparse repeats | 4 KiB | 6 | 213 | 179 | 178 | 1220 | 6.8x / 5.7x | 100.60 / 97.73 / 97.73 / 100.30 |
| random with sparse repeats | 4 KiB | 9 | 89 | 178 | 179 | 186 | 1.04x / 2.09x | 97.75 / 97.73 / 97.73 / 98.07 |
| random with sparse repeats | 64 KiB | 1 | 805 | 169 | 160 | 14400 | 85x / 18x | 100.00 / 95.02 / 95.02 / 100.00 |
| random with sparse repeats | 64 KiB | 6 | 131 | 120 | 115 | 932 | 7.8x / 7.1x | 100.00 / 95.03 / 95.03 / 99.69 |
| random with sparse repeats | 64 KiB | 9 | 92 | 119 | 114 | 82 | 0.69x / 0.89x | 95.06 / 95.03 / 95.03 / 95.03 |
| random with sparse repeats | 1 MiB | 1 | 771 | 152 | 150 | 15600 | 103x / 20x | 100.00 / 94.91 / 94.91 / 100.00 |
| random with sparse repeats | 1 MiB | 6 | 99 | 109 | 107 | 502 | 4.6x / 5.1x | 100.00 / 94.89 / 94.89 / 99.61 |
| random with sparse repeats | 1 MiB | 9 | 84 | 108 | 108 | 65 | 0.60x / 0.77x | 94.94 / 94.89 / 94.89 / 94.93 |
| base64 of random | 4 KiB | 1 | 5390 | 277 | 277 | 274 | 0.99x / 0.05x | 100.60 / 76.16 / 76.16 / 76.16 |
| base64 of random | 4 KiB | 6 | 1730 | 202 | 200 | 200 | 0.99x / 0.12x | 100.40 / 76.16 / 76.16 / 76.16 |
| base64 of random | 4 KiB | 9 | 114 | 202 | 201 | 199 | 0.99x / 1.75x | 76.17 / 76.16 / 76.16 / 76.16 |
| base64 of random | 64 KiB | 1 | 10200 | 164 | 164 | 163 | 0.99x / 0.02x | 100.00 / 75.24 / 75.24 / 75.24 |
| base64 of random | 64 KiB | 6 | 7160 | 117 | 117 | 116 | 0.99x / 0.02x | 100.00 / 75.24 / 75.24 / 75.24 |
| base64 of random | 64 KiB | 9 | 112 | 117 | 116 | 116 | 0.99x / 1.04x | 75.28 / 75.24 / 75.24 / 75.24 |
| base64 of random | 1 MiB | 1 | 9120 | 148 | 148 | 146 | 0.99x / 0.02x | 100.00 / 75.21 / 75.21 / 75.21 |
| base64 of random | 1 MiB | 6 | 4870 | 107 | 108 | 106 | 0.99x / 0.02x | 99.62 / 75.18 / 75.18 / 75.18 |
| base64 of random | 1 MiB | 9 | 94 | 107 | 107 | 106 | 0.99x / 1.13x | 75.24 / 75.18 / 75.18 / 75.18 |
| text and random, 16 KiB runs | 64 KiB | 1 | 225 | 181 | 181 | 230 | 1.27x / 1.02x | 79.30 / 76.95 / 76.95 / 71.99 |
| text and random, 16 KiB runs | 64 KiB | 6 | 148 | 100 | 95 | 107 | 1.07x / 0.72x | 76.27 / 71.76 / 71.76 / 71.03 |
| text and random, 16 KiB runs | 64 KiB | 9 | 54 | 80 | 71 | 82 | 1.02x / 1.52x | 74.76 / 71.56 / 71.50 / 70.72 |
| text and random, 16 KiB runs | 1 MiB | 1 | 220 | 170 | 170 | 289 | 1.70x / 1.31x | 78.64 / 76.26 / 76.26 / 71.67 |
| text and random, 16 KiB runs | 1 MiB | 6 | 142 | 93 | 77 | 99 | 1.06x / 0.70x | 75.42 / 71.61 / 71.52 / 70.26 |
| text and random, 16 KiB runs | 1 MiB | 9 | 50 | 73 | 61 | 71 | 0.97x / 1.42x | 74.28 / 71.33 / 71.29 / 70.01 |
| text (dickens) | 4 KiB | 1 | 181 | 166 | 167 | 165 | 0.99x / 0.91x | 51.30 / 48.92 / 48.92 / 48.92 |
| text (dickens) | 4 KiB | 6 | 111 | 103 | 103 | 102 | 0.99x / 0.92x | 48.69 / 48.00 / 48.00 / 48.00 |
| text (dickens) | 4 KiB | 9 | 52 | 91 | 91 | 91 | 1.00x / 1.75x | 47.89 / 47.83 / 47.83 / 47.83 |
| text (dickens) | 64 KiB | 1 | 185 | 225 | 223 | 223 | 0.99x / 1.21x | 44.22 / 42.33 / 42.33 / 42.33 |
| text (dickens) | 64 KiB | 6 | 104 | 87 | 86 | 87 | 1.00x / 0.84x | 40.49 / 39.10 / 39.10 / 39.10 |
| text (dickens) | 64 KiB | 9 | 24 | 50 | 50 | 50 | 1.00x / 2.08x | 39.05 / 38.78 / 38.78 / 38.78 |
| text (dickens) | 1 MiB | 1 | 184 | 234 | 234 | 232 | 0.99x / 1.26x | 43.02 / 41.07 / 41.07 / 41.07 |
| text (dickens) | 1 MiB | 6 | 105 | 85 | 84 | 84 | 0.99x / 0.80x | 38.76 / 37.47 / 37.47 / 37.47 |
| text (dickens) | 1 MiB | 9 | 20 | 43 | 43 | 43 | 1.00x / 2.15x | 37.21 / 36.97 / 36.97 / 36.97 |

`SkipFast` stores what its sample finds incompressible, so the sparse
repeats cost 2.6-5.4% at levels 1 and 6 (klauspost stores that input too)
and gzip output 0.1-0.15%. At level 9 it keeps the size of that input but
runs at 0.6x to 0.7x of the default from 64 KiB on. At level 1 on 4 KiB
klauspost is faster on incompressible data (0.8x). On the text and
random mix `SkipFast` writes 1-6% less than the default, and `SkipSafe`
runs 5-17% slower than the default at levels 6 and 9 for the same size.
At 4 KiB `SkipSafe` neither gains nor costs anything (0.98x to 1.02x of
the default), and neither does `SkipFast` on base64 and text (0.99x to
1.00x). On 4 KiB of sparse repeats at level 9 `SkipFast` runs at 1.04x of
the default and writes 0.3% more (98.07% against 97.73% of the input).

With `SetSmallInputTuning` (levels 1 and 6; `SkipSafe` turns the tuned
searches off, so it is not listed):

| input | size | level | tuned | tuned, `SkipFast` | output, % of input: default / tuned / tuned, `SkipFast` |
|---|---|---|---|---|---|
| zstd output | 4 KiB | 1 | 4120 | 4690 | 100.60 / 100.60 / 100.60 |
| zstd output | 4 KiB | 6 | 2390 | 4250 | 100.60 / 100.60 / 100.60 |
| zstd output | 64 KiB | 1 | 14500 | 14300 | 100.00 / 100.00 / 100.00 |
| zstd output | 64 KiB | 6 | 11200 | 9500 | 100.00 / 100.00 / 100.00 |
| zstd output | 1 MiB | 1 | 15600 | 15600 | 100.00 / 100.00 / 100.00 |
| zstd output | 1 MiB | 6 | 13200 | 7190 | 100.00 / 100.00 / 100.00 |
| gzip output | 4 KiB | 1 | 3770 | 4180 | 100.50 / 100.60 / 100.60 |
| gzip output | 4 KiB | 6 | 2260 | 3830 | 100.50 / 100.50 / 100.50 |
| gzip output | 64 KiB | 1 | 14600 | 14400 | 99.87 / 100.00 / 100.00 |
| gzip output | 64 KiB | 6 | 11100 | 9170 | 99.85 / 100.00 / 100.00 |
| gzip output | 1 MiB | 1 | 15400 | 15500 | 99.88 / 100.00 / 100.00 |
| gzip output | 1 MiB | 6 | 13000 | 6830 | 99.86 / 100.00 / 100.00 |
| random with sparse repeats | 4 KiB | 1 | 1540 | 3440 | 97.72 / 100.40 / 100.50 |
| random with sparse repeats | 4 KiB | 6 | 669 | 2370 | 97.73 / 100.20 / 100.50 |
| random with sparse repeats | 64 KiB | 1 | 13300 | 14300 | 95.02 / 100.00 / 100.00 |
| random with sparse repeats | 64 KiB | 6 | 2710 | 3420 | 95.03 / 99.93 / 99.99 |
| random with sparse repeats | 1 MiB | 1 | 14400 | 15400 | 94.91 / 100.00 / 100.00 |
| random with sparse repeats | 1 MiB | 6 | 7710 | 7100 | 94.89 / 100.00 / 100.00 |
| base64 of random | 4 KiB | 1 | 620 | 606 | 76.16 / 76.14 / 76.14 |
| base64 of random | 4 KiB | 6 | 546 | 542 | 76.16 / 76.14 / 76.14 |
| base64 of random | 64 KiB | 1 | 903 | 905 | 75.24 / 75.24 / 75.24 |
| base64 of random | 64 KiB | 6 | 882 | 880 | 75.24 / 75.24 / 75.24 |
| base64 of random | 1 MiB | 1 | 922 | 924 | 75.21 / 75.20 / 75.20 |
| base64 of random | 1 MiB | 6 | 908 | 909 | 75.18 / 75.20 / 75.20 |
| text and random, 16 KiB runs | 64 KiB | 1 | 371 | 371 | 76.95 / 78.35 / 78.35 |
| text and random, 16 KiB runs | 64 KiB | 6 | 222 | 223 | 71.76 / 76.10 / 76.10 |
| text and random, 16 KiB runs | 1 MiB | 1 | 319 | 319 | 76.26 / 78.74 / 78.74 |
| text and random, 16 KiB runs | 1 MiB | 6 | 218 | 217 | 71.61 / 75.17 / 75.17 |
| text (dickens) | 4 KiB | 1 | 202 | 201 | 48.92 / 49.91 / 49.91 |
| text (dickens) | 4 KiB | 6 | 129 | 129 | 48.00 / 48.37 / 48.37 |
| text (dickens) | 64 KiB | 1 | 244 | 244 | 42.33 / 44.58 / 44.58 |
| text (dickens) | 64 KiB | 6 | 125 | 125 | 39.10 / 40.26 / 40.26 |
| text (dickens) | 1 MiB | 1 | 211 | 212 | 41.07 / 42.08 / 42.08 |
| text (dickens) | 1 MiB | 6 | 124 | 122 | 37.47 / 38.56 / 38.56 |

**arm64.** On an arm64 server core (Neoverse-N1; dickens, mozilla,
ooffice, xml and x-ray whole; libdeflate built from source with gcc -O2),
compression is 95-104% of libdeflate's speed at levels 1 to 6, 106% at 7,
116% at 8 and 119% at 9 (geomeans, measured on 2026-12-29: one run per row
at levels 1 to 6, the median of two at 7 to 9; single runs vary by about
8%). At levels 7 to 9 x-ray, which has few matches, is the lowest row
(86-91%) and mozilla or dickens the highest (121-138%). With
`SetSmallInputTuning`, levels 1 to 6 run at 1.19x to 1.47x
klauspost/compress/gzip v1.20.5 at the same level on pieces of 4, 16 and
64 KiB. In an earlier measurement level 12 was at 113.0% and decompression at
97.4-98.8% by level (rows 95.6-102.2%), and the pure-Go code ran at 57-76% of
libdeflate for compression and 52-56% for decompression.

## LZ4


Single-threaded frame speed against C `lz4` v1.11.1 (`lz4 -b<L> -T1 -B4M`:
one frame per file, 4 MiB independent blocks, no checksums) on the 12
Silesia files, and on the same files in 64 KiB blocks (`-B64K`), measured
with `bench/compare-lz4.sh -p -n 5` on 2026-12-23 (median of five
interleaved runs, each round over every row, each run the best mean of
~1 s windows over 3 s, pinned to one core). **The output is
byte-identical** (equal ratios on every row). **Every level compresses at
101 to 110% of C's speed (geomean per level and block size); decoding runs
at 102 to 103% in 4 MiB blocks and 99% in 64 KiB blocks.** Treat a few
percent as noise; other CPUs give other numbers.

| compression level | 4 MiB blocks, geomean | lowest row | 64 KiB blocks, geomean | lowest row |
|---|---|---|---|---|
| 1 (fast) | 101.4% | 98.1% (nci) | 104.6% | 99.6% (nci) |
| 2 (LZ4MID) | 108.6% | 104.0% (dickens) | 108.4% | 103.4% (nci) |
| 9 (hash chain) | 108.9% | 103.3% (nci) | 109.5% | 104.5% (nci) |
| 12 (optimal) | 105.1% | 100.0% (nci) | 105.7% | 100.3% (nci) |

Level 1 is below C on 6 of its 24 rows (98.1 to 99.9%), the other levels
on none. The far rows of the previous run (dickens at level 1, samba and
xml at level 9, mozilla at level 1, all in 4 MiB blocks) measure 99.4%,
108.5%, 106.0% and 99.7%.

| decompression level | 4 MiB blocks, geomean | lowest row | 64 KiB blocks, geomean | lowest row |
|---|---|---|---|---|
| 1 | 103.3% | 99.2% (mozilla) | 98.8% | 96.3% (x-ray) |
| 2 | 103.1% | 97.7% (x-ray) | 99.1% | 95.7% (sao) |
| 9 | 102.5% | 97.4% (x-ray) | 99.1% | 94.4% (sao) |
| 12 | 103.0% | 99.5% (x-ray) | 99.0% | 95.8% (x-ray) |

38 of the 96 decompression rows are below C: 5 of the 48 in 4 MiB blocks
and 33 of the 48 in 64 KiB blocks. reymont at level 12 in 4 MiB blocks,
far below the rest in the previous run (78.6%), measures 106.9%.

Columns of 8-byte integers (the five generated columns of the
[zstd section](#zstd), 8 MiB each, frames of 1 MiB blocks;
`bench/compare-lz4.sh -p -mode d -B 1M -n 5` on 2026-12-25) decode faster
than C where the block is short matches at offset 8: on amd64 a second
fast loop loads such a match before it stores the literals, chosen per
block. Percentages of C's speed:

| column | level 1: ours / pierrec | level 9: ours / pierrec |
|---|---|---|
| timestamps in seconds, steps of 1 or 2 | 390.3% / 111.0% | 394.7% / 114.8% |
| ids growing by 0 to 15 | 226.3% / 99.2% | 232.8% / 112.5% |
| timestamps in milliseconds, 0 to 2 s apart | 318.9% / 101.5% | 309.7% / 94.6% |
| random ids below 10^6 | 108.0% / 91.0% | 103.2% / 90.6% |
| 16-byte rows: a counter and a small random value | 116.9% / 92.6% | 119.7% / 94.2% |

C decodes the first three at 0.9 to 1.1 GB/s and we at 2.3 to 3.7 GB/s.

Levels 3 to 8, 10 and 11, from an earlier run on
another CPU (xml, dickens and ooffice in 4 MiB blocks, `silesia.tar` in
64 KiB blocks):

| level | xml | dickens | ooffice | geomean | silesia.tar, 64 KiB |
|---|---|---|---|---|---|
| 3 (hash chain) compression | 107.7% | 111.3% | 109.9% | 109.6% | 111.5% |
| 4 compression | 109.3% | 115.5% | 112.2% | 112.3% | 112.7% |
| 5 compression | 108.9% | 115.9% | 112.2% | 112.3% | 112.5% |
| 6 compression | 107.9% | 112.7% | 111.5% | 110.7% | 111.2% |
| 7 compression | 105.9% | 110.4% | 110.5% | 108.9% | 110.0% |
| 8 compression | 104.8% | 108.6% | 109.9% | 107.7% | 108.8% |
| 10 (optimal) compression | 104.7% | 104.0% | 108.1% | 105.6% | 108.5% |
| 11 compression | 104.6% | 103.6% | 108.6% | 105.6% | 108.6% |

The HC levels gain most from running the whole parser in one routine: C
inlines `LZ4HC_InsertAndGetWiderMatch` into each parser, and so does the
assembly. C's `-T1` runs its job mode with one worker thread, which costs C
about 2% against `--single-thread`. The pure-Go build (`-tags noasm`) is
slower (measured before the assembly: 40 to 55% of C at level 1, 15 to 25%
for decoding).

**arm64.** On an arm64 server core (the same method with 4 MiB blocks on
dickens, mozilla, ooffice, xml and x-ray, C built from source with gcc -O2),
compression is 102.0% of C's speed at level 1, 100.8% at 2, 104.8% at 9 and
103.6% at 12 (geomean; the lowest row is level 2 on dickens, 92.7%), and
decompression 97.9% (level 1) and 98.3% (level 9); the pure-Go code ran at
37-59% of C for compression and 28-30% for decompression on the same core.

The other frame modes, against C with `--single-thread` (the same method,
from an earlier run on an i9-13900H core; xml, dickens and ooffice; equal
ratios on every row): linked blocks
(`-BD`), a dictionary (`-D`: 64 KiB from the middle of the file, digested
once into a CDict; with 4 MiB blocks C copies the dictionary state into the
stream at every level but 2, which searches the attached dictionary for
the whole block), and `--favor-decSpeed`. The lowest rows, level 1 with a
dictionary on xml in 4 MiB blocks (98.5%, four runs between 97.8 and
98.7%) and `favorDecSpeed` at level 10 on xml (98.9 to 99.3%), are below C
by about 1%; cells within 2% of 100% are noise-level.

| mode, level | 4 MiB: xml | dickens | ooffice | 64 KiB: xml | dickens | ooffice |
|---|---|---|---|---|---|---|
| linked, 1 | 101.5% | 101.7% | 102.0% | 101.2% | 102.2% | 100.6% |
| linked, 2 | 100.4% | 100.6% | 103.3% | 100.1% | 100.3% | 102.8% |
| linked, 4 | 107.2% | 112.1% | 108.9% | 106.8% | 107.5% | 109.2% |
| linked, 9 | 103.8% | 106.7% | 107.4% | 103.9% | 106.4% | 106.3% |
| linked, 12 | 104.4% | 103.0% | 107.7% | 104.1% | 103.0% | 108.2% |
| dictionary, 1 | 98.5% | 100.2% | 101.5% | 104.5% | 100.3% | 103.1% |
| dictionary, 2 | 101.0% | 100.9% | 106.0% | 103.2% | 102.4% | 105.3% |
| dictionary, 4 | 104.8% | 112.1% | 109.2% | 103.9% | 110.6% | 108.5% |
| dictionary, 9 | 103.5% | 106.6% | 105.4% | 103.7% | 105.8% | 104.4% |
| dictionary, 12 | 103.8% | 103.1% | 107.3% | 103.8% | 100.7% | 105.7% |
| favorDecSpeed, 10 | 99.3% | 100.6% | 103.8% | 98.9% | 100.4% | 103.9% |
| favorDecSpeed, 11 | 100.3% | 100.0% | 104.3% | 99.5% | 100.0% | 104.3% |
| favorDecSpeed, 12 | 102.3% | 100.0% | 104.4% | 102.1% | 100.0% | 105.2% |
| linked, 1 decompression | 103.6% | 101.1% | 103.2% | 101.4% | 100.5% | 98.8% |
| linked, 9 decompression | 103.4% | 101.8% | 104.0% | 100.8% | 101.0% | 101.0% |

Before this assembly the same rows measured 58 to 64% (level 2 with a
dictionary), 57 to 87% (HC levels with a dictionary), 62 to 81%
(`favorDecSpeed`) and 70 to 98% (HC levels, linked 64 KiB blocks).

Multi-threaded frames (`NbWorkers`, against C's `lz4 -T<n>`, which reads
its stable input in place as `UpdateStable` does; from the same earlier
run on the i9-13900H) on `silesia.tar`, 64 KiB blocks, both pinned to the
same 8 cores (one thread each, no SMT
siblings), median of three interleaved runs (MB/s, Go then C, and Go's %
of C); the ratios are equal, linked frames included (C's job output):

| threads | independent, level 1 | independent, level 9 | linked, level 1 | linked, level 9 |
|---|---|---|---|---|
| 1 | 398 / 383 (103.8%) | 21.5 / 19.4 (110.8%) | 379 / 366 (103.7%) | 21.0 / 19.2 (109.4%) |
| 2 | 807 / 680 (118.7%) | 41.7 / 38.4 (108.6%) | 749 / 723 (103.6%) | 42.2 / 37.7 (111.9%) |
| 4 | 1534 / 1483 (103.4%) | 79.0 / 74.8 (105.6%) | 1492 / 1413 (105.6%) | 80.9 / 75.1 (107.7%) |
| 8 | 2543 / 2576 (98.7%) | 147 / 145 (101.2%) | 2485 / 2409 (103.1%) | 147 / 145 (101.0%) |

Level 9 scales 6.8 times from 1 to 8 threads (C 7.5 times, from a slower
start); level 1 at 8 threads (2.5 GB/s) is within noise of C. The 2-thread
independent row's C value was low in each of its runs.

### Compared with pierrec/lz4

[pierrec/lz4/v4](https://github.com/pierrec/lz4) v4.1.33 is timed by
`bench/compare-lz4.sh -p` (`bench/lz4`, a nested module) with the same
method, interleaved with C and ours: one reused `lz4.Writer` per pass
(independent blocks, no checksums, `ConcurrencyOption(1)`, 4 MiB writes),
and for decompression one reused `lz4.Reader` decoding our frames, which
are C's, so all three decoders see the same input. pierrec's levels are its
own: level 1 runs its default `Fast` compressor, level 9 `CompressorHC`
`Level1` (up to 512 candidates per position, the nearest to C's 256 at
level 9) and level 12 `Level9` (its highest; pierrec has no optimal
parser). Its output differs from C's, so its ratio is shown. From the
same runs as the tables above (median of five interleaved runs, 3 s each).

![LZ4 compression: speed vs ratio](bench/img/lz4-compress.svg)

Compression, geometric means over the Silesia files but x-ray (on x-ray
pierrec leaves the data almost uncompressed, ratio 1.00 to 1.07 against
C's 1.01 to 1.18, at up to 195 times C's speed):

| level | 4 MiB: ours / pierrec (% of C) | ratio: C and ours / pierrec | 64 KiB: ours / pierrec (% of C) | ratio: C and ours / pierrec |
|---|---|---|---|---|
| 1 | 101.0% / 56.1% | 2.195 / 2.356 | 103.9% / 66.9% | 2.124 / 2.172 |
| 9 | 108.5% / 126.6% | 2.941 / 2.799 | 109.1% / 165.0% | 2.622 / 2.509 |
| 12 | 104.7% / 194.8% | 2.973 / 2.802 | 104.9% / 283.3% | 2.642 / 2.510 |

Decompression, geometric means over all 12 files (every decoder reads the
same frames, so x-ray is included):

| level | 4 MiB: ours / pierrec (% of C) | 64 KiB: ours / pierrec (% of C) |
|---|---|---|
| 1 | 103.3% / 80.4% | 98.8% / 84.3% |
| 2 | 103.1% / 86.6% | 99.1% / 84.3% |
| 9 | 102.5% / 85.6% | 99.1% / 83.6% |
| 12 | 103.0% / 86.1% | 99.0% / 83.7% |

pierrec's `Fast` compresses more than C's level 1 (7.3% higher ratio,
geomean of the 4 MiB rows) at 56% of its speed. Its HC levels compress
5-6% less than C's levels 9 and 12, and are faster than those two levels
on most rows (geomean 126.6% and 194.8% of C), but **at the same ratio our
lower levels are faster: 1.8x and 2.0x as fast as pierrec's HC, and 1.4x
as fast as its `Fast`** (the chart above, every level of both libraries on
`silesia.tar` in 64 KiB blocks). `Level1` and `Level9` give almost the
same ratio. It decodes at 80-87% of C's speed (geomean per level and
block size).

