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
  benchmark row, our zstd compresses at **103.9%** and decompresses at
  **102.6%** of C zstd's speed; DEFLATE at **103.9%** and **98.4%** of
  libdeflate's (decompression over levels 1 to 9, as the chart; 98.1% with
  level 12); LZ4 at **103%** and **98%** of C lz4's.
- **Decompression against the other Go libraries** (every library decodes
  the same C-made data, so the bars compare like with like): we decode
  DEFLATE about **4.4x as fast as Go's `compress/flate`** and **3.3x as fast
  as klauspost**, zstd **1.2x as fast as klauspost**, and LZ4 **1.2x as fast
  as pierrec/lz4**.
- **Compression against the other Go libraries: faster at the same output
  size, at every level except klauspost's DEFLATE levels 1 and 2, which are
  even.** Their level N is not C's level N (most do less
  work and write larger output), so the chart below compares speed at the
  same compression ratio, across every level of every library. At the same
  ratio we compress **1.5x to 2.6x as fast as klauspost** (zstd), **1.0x to
  6.5x as fast as klauspost** and **1.2x to 7.4x as fast as Go's
  `compress/flate`** (DEFLATE), and **1.4x to 1.9x as fast as pierrec/lz4**
  (LZ4). The two 1.0x points are klauspost's DEFLATE levels 1 and 2 (0.99x
  and 1.00x, within noise), whose output is 9% and 6% larger than our
  fastest level's.

![Compression speed against ratio, every level of every library](bench/img/frontier.svg)

Single-threaded, one core, Silesia corpus. The bar chart and the tables
are the median of three interleaved runs, as geometric means over every
file, block size and level; the speed-against-ratio chart is one input per
codec at every level, the fastest of three runs (`bench/sweep.sh`). Treat
differences of a few percent as noise. The per-codec sections below have
every row; the charts come from `bench/plot.py`.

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

Against C zstd v1.5.7 and klauspost/compress/zstd v1.20.3 (16
Silesia rows per level; [details](#zstd)):

| level | compression: ours / klauspost | ratio: C and ours / klauspost | decompression: ours / klauspost |
|---|---|---|---|
| 1 | 99.8% / 71.3% | 2.877 / 2.844 | 105.5% / 85.6% |
| 3 | 99.8% / 77.3% | 3.146 / 3.087 | 102.7% / 86.5% |
| 7 | 108.8% / 155.3% | 3.453 / 3.236 | 103.4% / 89.1% |
| 11 | 107.6% / 82.0% | 3.591 / 3.483 | 98.9% / 83.3% |
| **all** | **103.9%** / 91.5% | 3.255 / 3.154 | **102.6%** / 86.1% |

### DEFLATE by level

Against libdeflate v1.26, Go's `compress/flate` and
klauspost/compress/flate v1.20.3 (15 Silesia rows per level; the Go
libraries have no levels 10 to 12; [details](#deflate-gzip-and-zlib)):

| level | compression: ours / `compress/flate` / klauspost | ratio: libdeflate and ours / the other two | decompression: ours / `compress/flate` / klauspost |
|---|---|---|---|
| 1 | 102.1% / 87.0% / 105.1% | 2.810 / 2.592 | 98.2% / 21.9% / 29.5% |
| 3 | 101.4% / 109.3% / 127.7% | 2.950 / 2.755 | 98.2% / 22.1% / 29.4% |
| 6 | 100.3% / 102.4% / 124.4% | 3.097 / 2.973 | 99.7% / 21.8% / 28.8% |
| 9 | 100.6% / 54.5% / 61.7% | 3.147 / 3.095 | 97.4% / 22.8% / 30.4% |
| 12 | 115.7% / - / - | 3.253 / - | 97.2% / - / - |

### LZ4 by level

Against C lz4 v1.11.1 and pierrec/lz4/v4 v4.1.33 (frames of 4 MiB
blocks; the Silesia files but x-ray, which pierrec leaves almost
uncompressed; pierrec's levels mapped as described in
[its comparison](#compared-with-pierreclz4)):

| level | compression: ours / pierrec | ratio: C and ours / pierrec | decompression: ours / pierrec |
|---|---|---|---|
| 1 | 102.5% / 58.2% | 2.195 / 2.356 | 98.6% / 83.1% |
| 2 | 96.3% / - | 2.518 / - | 98.4% / 86.3% |
| 9 | 105.2% / 128.8% | 2.941 / 2.799 | 97.6% / 85.9% |
| 12 | 104.4% / 191.4% | 2.973 / 2.802 | 95.8% / 84.1% |

## zstd


Single-threaded speed against C `zstd` v1.5.7 (`zstd -b -T1`) and
[klauspost/compress/zstd](https://github.com/klauspost/compress) v1.20.3,
over the Silesia corpus: the 12 files whole, plus `silesia.tar` in
independent 16 KiB, 128 KiB, 1 MiB and 4 MiB blocks (16 rows per level).
Checksums are off, and each cell is the median of three interleaved runs
of `bench/compare.sh -k`. Treat differences of a few percent as noise.

![zstd compression: speed vs ratio](bench/img/zstd-compress.svg)

**Compression.** **Our output is byte-identical to C's**, so speed is the only
difference between the two. klauspost produces different output: its named
levels are its own and do not match C's, so the chart plots speed against
compression ratio instead of speed alone. A point further up and to the
right is better.

| level | ours, % of C's speed (geomean) | ours, lowest row | klauspost, % of C's speed | ratio, C and ours | ratio, klauspost |
|---|---|---|---|---|---|
| 1 | 99.8% | 90.7% (sao) | 71.3% | 2.877 | 2.844 |
| 3 | 99.8% | 96.5% (sao) | 77.3% | 3.146 | 3.087 |
| 7 | 108.8% | 100.1% (sao) | 155.3% | 3.453 | 3.236 |
| 11 | 107.6% | 97.4% (`silesia.tar`, 1 MiB blocks) | 82.0% | 3.591 | 3.483 |
| **all** | **103.9%** | | 91.5% | 3.255 | 3.154 |

Ratios are geometric means over the 16 rows of each level. klauspost's
`SpeedBetterCompression` (level 7) is faster than C's level 7 because it
compresses less (6.3% below C's ratio); its other levels are 18-29% slower
than C and compress 1-3% less.

![zstd decompression: % of C](bench/img/zstd-decompress.svg)

**Decompression.** Every library decodes the same frames (ours, which are
C's), so the bars compare like with like. Geometric mean of the
percentage of C's speed:

| level | ours | klauspost |
|---|---|---|
| 1 | 105.5% | 85.6% |
| 3 | 102.7% | 86.5% |
| 7 | 103.4% | 89.1% |
| 11 | 98.9% | 83.3% |
| **all** | **102.6%** | 86.1% |

Three rows are far below the rest: `silesia.tar` in 4 MiB blocks at level
11 (66.3%), in 1 MiB blocks at level 3 (70.5%), and x-ray at level 7
(73.8%). klauspost is low on the same three rows (57-62% of C, against
78% or more on its other rows of the same input), which points at the
machine rather than the decoder. Two rows are far above (`silesia.tar` in 16 KiB
blocks at levels 1 and 7, about 151%). Without these five, our lowest row
is 93.9% (nci at level 3, osdb at level 7, samba at level 11). klauspost
falls to 47-74% of C on the 128 KiB and 16 KiB rows.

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
[klauspost/compress/flate](https://github.com/klauspost/compress) v1.20.3,
over the Silesia corpus: the 12 files whole, plus `silesia.tar` in
independent 16 KiB, 128 KiB and 1 MiB blocks (15 rows per level). Each cell
is the median of three interleaved runs of `bench/gzip/compare.sh`
(compression and decompression from separate runs); amd64 assembly on.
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
| 1 | 102.1% | 84.1% (`silesia.tar`, 1 MiB blocks; the other 14 rows are 98.6-133%) | 87.0% | 105.1% | 2.810 | 2.592 |
| 3 | 101.4% | 96.7% (nci) | 109.3% | 127.7% | 2.950 | 2.755 |
| 6 | 100.3% | 94.3% (webster) | 102.4% | 124.4% | 3.097 | 2.973 |
| 9 | 100.6% | 78.8% (`silesia.tar`, 1 MiB blocks; the other 14 rows are 96.4-123%) | 54.5% | 61.7% | 3.147 | 3.095 |
| 12 | 115.7% | 91.5% (`silesia.tar`, 1 MiB blocks; the other 14 rows are 105-145%) | - | - | 3.253 | - |

Ratios are geometric means over the 15 rows of each level. Go 1.27's
`compress/flate` and klauspost produce the same compressed size on 59 of
the 60 rows (on the other, level 9 on `silesia.tar` in 128 KiB blocks,
the ratios are 3.046 and 3.045), so they share a ratio column; klauspost is the faster of the two. At levels 3 and 6 both
are faster than libdeflate and compress 4-7% less.

![DEFLATE decompression: % of libdeflate](bench/img/deflate-decompress.svg)

**Decompression.** Every library decodes the same libdeflate streams, so
the bars compare like with like. Geometric mean of the percentage of
libdeflate's speed:

| level | ours | Go `compress/flate` | klauspost |
|---|---|---|---|
| 1 | 98.2% | 21.9% | 29.5% |
| 3 | 98.2% | 22.1% | 29.4% |
| 6 | 99.7% | 21.8% | 28.8% |
| 9 | 97.4% | 22.8% | 30.4% |
| 12 | 97.2% | - | - |

Our lowest decompression row is x-ray at level 12 (94.3%). **We decompress
about 4.4 times as fast as the Go standard library and 3.3 times as fast as
klauspost.**

The decoder's margin against libdeflate depends on the CPU and on code
layout: the fast loop's alignment is tuned, and on another CPU the same
code measured 100.2-100.6% of libdeflate. The pure-Go build (`-tags noasm`)
is slower and is not measured here. The decompression chart is drawn from
the `bench/gzip/compare.sh` output by `bench/plot.py`. The compression chart has every level of each library
(`bench/sweep.sh`, `bench/plot.py frontier`); its labels give our speed at
the same ratio divided by theirs.

**arm64.** On an arm64 server core (the same method on dickens, mozilla,
ooffice, xml and x-ray whole; libdeflate built from source with gcc -O2),
compression is 97.0% of libdeflate's speed at level 1, 97.5% at 6, 100.9%
at 9 and 113.0% at 12 (geomean; the lowest row is level 1 on x-ray,
93.5%), and decompression 97.4-98.8% by level (rows 95.6-102.2%). The
pure-Go code ran at 57-76% of libdeflate for compression and 52-56% for
decompression on the same core.

## LZ4


Single-threaded frame speed against C `lz4` v1.11.1 (`lz4 -b<L> -T1 -B4M`:
one frame per file, 4 MiB independent blocks, no checksums) on the 12
Silesia files, and on the same files in 64 KiB blocks (`-B64K`), measured
with `bench/compare-lz4.sh -p` (median of three interleaved runs, each the
best mean of ~1 s windows over 3 s, pinned to one core). **The output is
byte-identical** (equal ratios on every row). **Levels 1, 9 and 12
compress at 102 to 111% of C's speed, level 2 at 96 to 98%; decoding runs
at 96 to 99%.** Treat a few percent as noise; other CPUs give other
numbers.

| compression level | 4 MiB blocks, geomean | lowest row | 64 KiB blocks, geomean | lowest row |
|---|---|---|---|---|
| 1 (fast) | 102.9% | 73.9% (dickens)* | 102.1% | 95.8% (nci) |
| 2 (LZ4MID) | 96.2% | 93.0% (reymont) | 97.7% | 94.9% (reymont) |
| 9 (hash chain) | 105.9% | 85.2% (samba)* | 110.8% | 104.7% (nci) |
| 12 (optimal) | 104.7% | 100.8% (dickens) | 106.8% | 101.8% (reymont) |

Level 2 is below C on 21 of its 24 rows. \* Three 4 MiB rows are far from
the same file in 64 KiB blocks: dickens at level 1 (73.9%, against
102.9%), samba and xml at level 9 (85.2% and 87.2%, against 110.2% and
110.4%); mozilla at level 1 is far the other way (145.0%, against 107.3%).
Without them, the lowest 4 MiB rows are 97.5% (nci) at level 1 and 103.3%
(nci) at level 9.

| decompression level | 4 MiB blocks, geomean | lowest row | 64 KiB blocks, geomean | lowest row |
|---|---|---|---|---|
| 1 | 98.9% | 94.0% (webster) | 97.4% | 94.1% (reymont) |
| 2 | 98.4% | 95.7% (reymont) | 98.1% | 95.7% (dickens) |
| 9 | 97.6% | 94.5% (mozilla) | 97.7% | 96.2% (dickens) |
| 12 | 96.0% | 78.6% (reymont)* | 97.4% | 94.4% (ooffice) |

81 of the 96 decompression rows are below C. \* reymont at level 12 in
4 MiB blocks (78.6%) is far from the same file in 64 KiB blocks (96.5%),
and pierrec is low on that row too (71.2% of C, against 79% or more on its
other level-12 rows); without it, level 12's lowest 4 MiB row is 93.0%
(sao). samba at level 1 in 4 MiB blocks is far the other way (114.8%,
against 97.4%).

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

The other frame modes, against C with `--single-thread` (the same method;
xml, dickens and ooffice; equal ratios on every row): linked blocks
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
its stable input in place as `UpdateStable` does) on `silesia.tar`, 64 KiB
blocks, both pinned to the same 8 cores (one thread each, no SMT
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
same runs as the tables above (median of three interleaved runs, 3 s each).

![LZ4 compression: speed vs ratio](bench/img/lz4-compress.svg)

Compression, geometric means over the Silesia files but x-ray (on x-ray
pierrec leaves the data almost uncompressed, ratio 1.00 to 1.07 against
C's 1.01 to 1.18, at up to 195 times C's speed):

| level | 4 MiB: ours / pierrec (% of C) | ratio: C and ours / pierrec | 64 KiB: ours / pierrec (% of C) | ratio: C and ours / pierrec |
|---|---|---|---|---|
| 1 | 102.5% / 58.2% | 2.195 / 2.356 | 102.1% / 65.1% | 2.124 / 2.172 |
| 9 | 105.2% / 128.8% | 2.941 / 2.799 | 110.5% / 163.8% | 2.622 / 2.509 |
| 12 | 104.4% / 191.4% | 2.973 / 2.802 | 106.3% / 293.1% | 2.642 / 2.510 |

Decompression, geometric means over all 12 files (every decoder reads the
same frames, so x-ray is included):

| level | 4 MiB: ours / pierrec (% of C) | 64 KiB: ours / pierrec (% of C) |
|---|---|---|
| 1 | 98.9% / 80.2% | 97.4% / 84.1% |
| 2 | 98.4% / 85.1% | 98.1% / 83.6% |
| 9 | 97.6% / 85.3% | 97.7% / 83.7% |
| 12 | 96.0% / 83.7% | 97.4% / 82.9% |

pierrec's `Fast` compresses more than C's level 1 (7.3% higher ratio,
geomean of the 4 MiB rows) at 58% of its speed. Its HC levels compress
5-6% less than C's levels 9 and 12, and are faster than those two levels
on most rows (geomean 128.8% and 191.4% of C), but **at the same ratio our
lower levels are faster: 1.7x and 1.9x as fast as pierrec's HC, and 1.4x
as fast as its `Fast`** (the chart above, every level of both libraries on
`silesia.tar` in 64 KiB blocks). `Level1` and `Level9` give almost the
same ratio. It decodes at 80-85% of C's speed (geomean per level and
block size).

