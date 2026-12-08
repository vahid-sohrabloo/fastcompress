package deflate

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/vahid-sohrabloo/fastcompress/internal/creftest"
	"github.com/vahid-sohrabloo/fastcompress/internal/deflatetest"
)

// corpusCase returns the bytes of the deflatetest case named name.
func corpusCase(t testing.TB, name string) []byte {
	t.Helper()
	for _, cs := range deflatetest.Cases(true) {
		if cs.Name == name {
			return cs.Data
		}
	}
	t.Fatalf("no corpus case %q", name)
	return nil
}

// skipStatsOf returns c's shortcut counters (zero if it was never on).
func skipStatsOf(c *Compressor) skipStats {
	if c.skip == nil {
		return skipStats{}
	}
	return c.skip.stats
}

func cat(parts ...[]byte) []byte {
	var b []byte
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

// skipCompress compresses src at level with the shortcut on or off into a
// CompressBound buffer, checks that the exact-size buffer gives the same
// result and one byte less gives 0, and returns the output and the
// shortcut's counters for the first call.
func skipCompress(t *testing.T, level int, on bool, src []byte) ([]byte, skipStats) {
	t.Helper()
	c := mustCompressor(t, level)
	c.SetSkipIncompressible(on)
	dst := make([]byte, c.CompressBound(len(src)))
	n := c.Compress(dst, src)
	if n == 0 {
		t.Fatalf("level %d: CompressBound buffer too small", level)
	}
	st := skipStatsOf(c)
	exact := make([]byte, n)
	if m := c.Compress(exact, src); m != n || !bytes.Equal(exact, dst[:n]) {
		t.Fatalf("level %d: exact-size buffer gave %d, want %d (equal %v)", level, m, n, bytes.Equal(exact[:m], dst[:n]))
	}
	if m := c.Compress(dst[:n-1], src); m != 0 {
		t.Fatalf("level %d: one byte short gave %d, want 0", level, m)
	}
	return exact, st
}

// skipRunNoise is the size change, in bytes, one stored run may cause
// through the moved block boundaries around it (the blocks before and after
// it are split differently from libdeflate's) and the matchfinder state
// after it; see TestSkipIncompressibleBoundaryNoise for the measurement.
const skipRunNoise = 768

// skipSizeLimit is the largest output with the shortcut on accepted for an
// input that is off bytes long with it off (libdeflate's size), when the
// shortcut stored st.skipped bytes in st.runs runs: what the stored data
// may lose (a stored segment's estimated coded size is at least 99% of it;
// libdeflate is measured at 99.5% or more on them, so 0.5%), plus the
// block-boundary noise of each run, plus 64 bytes of headers.
func skipSizeLimit(off int, st skipStats) int {
	return off + st.skipped/200 + st.runs*skipRunNoise + 64
}

// quickCompress is skipCompress without the buffer-size checks.
func quickCompress(t *testing.T, level int, on bool, src []byte) ([]byte, skipStats) {
	t.Helper()
	c := mustCompressor(t, level)
	c.SetSkipIncompressible(on)
	dst := make([]byte, c.CompressBound(len(src)))
	return dst[:c.Compress(dst, src)], skipStatsOf(c)
}

// skipInputs are the inputs the shortcut must handle: random data (whole,
// and at the segment boundaries), repeated random data (incompressible to
// an order-0 estimate, compressible by LZ77), and compressible data around
// random runs of every matchfinder slide case (no slide, one, several).
func skipInputs(t testing.TB) []deflatetest.Case {
	text := corpusCase(t, "size-text/1048576")
	rnd := randData(42, 1<<20+333)
	chunk := randData(43, 32<<10)
	var cs []deflatetest.Case
	add := func(name string, b []byte) { cs = append(cs, deflatetest.Case{Name: name, Data: b}) }
	for _, n := range []int{skipSegmentLen - 1, skipSegmentLen, skipSegmentLen + minBlockLength - 1,
		skipSegmentLen + minBlockLength, 3*skipSegmentLen + 1, 300001, len(rnd)} {
		add(fmt.Sprintf("random/%d", n), rnd[:n])
	}
	add("repeat-30k-x8", bytes.Repeat(chunk[:30<<10], 8))
	// A 32 KiB period is out of reach (the matchfinders' longest distance
	// is 32767): libdeflate stores it all, as the shortcut does.
	add("period-32k-x8", bytes.Repeat(chunk, 8))
	add("repeat-20k-x10", bytes.Repeat(chunk[:20<<10], 10))
	add("repeat-1k-x96", bytes.Repeat(chunk[:1<<10], 96))
	// Random data with a short periodic run every 4 KiB (a percent or so
	// that LZ77 saves and an order-0 estimate does not see).
	periodic := append([]byte(nil), rnd[:256<<10]...)
	for i := 0; i+4096 <= len(periodic); i += 4096 {
		copy(periodic[i:i+300], bytes.Repeat([]byte("\x1a\x34\x68\xd0\xa0\x41\x83\x06\x0d"), 34))
	}
	add("random-with-periodic-runs", periodic)
	// text, random, the same text: the text after the run matches into the
	// text before it when the run is less than a window long.
	for _, r := range []int{20 << 10, 40 << 10, 70 << 10, 200 << 10} {
		add(fmt.Sprintf("text-random%d-text", r), cat(text[:8<<10], rnd[:r], text[:8<<10], text[100<<10:300<<10]))
	}
	add("text-random-text", cat(text[:200<<10], rnd[:300<<10], text[200<<10:400<<10]))
	add("random-text", cat(rnd[:100<<10], text[:100<<10]))
	add("text-random", cat(text[:100<<10], rnd[:100<<10]))
	return cs
}

// The shortcut on every level that searches for matches: the output
// decodes, random data is stored whole, data LZ77 compresses is not
// skipped, and mixed data compresses as well as with the shortcut off.
func TestSkipIncompressibleRoundTrip(t *testing.T) {
	d := NewDecompressor()
	var buf []byte
	for _, cs := range skipInputs(t) {
		for l := 1; l <= 12; l++ {
			if testing.Short() && l != 1 && l != 2 && l != 6 && l != 8 && l != 10 {
				continue
			}
			name := fmt.Sprintf("%s level %d", cs.Name, l)
			on, st := skipCompress(t, l, true, cs.Data)
			off, offSt := skipCompress(t, l, false, cs.Data)
			skipped := st.skipped
			if offSt.skipped != 0 {
				t.Fatalf("%s: shortcut off stored %d bytes", name, offSt.skipped)
			}
			roundTrip(t, d, name, cs.Data, on, &buf)
			switch {
			case len(cs.Data) < skipSegmentLen:
				if skipped != 0 || !bytes.Equal(on, off) {
					t.Fatalf("%s: input shorter than a segment: skipped %d, equal %v", name, skipped, bytes.Equal(on, off))
				}
			case len(cs.Data) >= 3*skipSegmentLen && cs.Name[:7] == "random/":
				if skipped != len(cs.Data) {
					t.Fatalf("%s: skipped %d of %d bytes", name, skipped, len(cs.Data))
				}
			case cs.Name[:7] == "repeat-":
				// Only (part of) the first copy is incompressible.
				if skipped > 32<<10 || len(on) > len(cs.Data)/4 {
					t.Fatalf("%s: skipped %d bytes, %d of %d bytes out", name, skipped, len(on), len(cs.Data))
				}
			case cs.Name == "random-with-periodic-runs":
				if skipped != 0 {
					t.Fatalf("%s: skipped %d bytes of LZ77-compressible data", name, skipped)
				}
			}
			if skipped == 0 && !bytes.Equal(on, off) {
				t.Fatalf("%s: nothing skipped, yet the output differs", name)
			}
			if len(on) > skipSizeLimit(len(off), st) {
				t.Fatalf("%s: %d bytes with the shortcut, %d without", name, len(on), len(off))
			}
		}
	}
}

// Level 0 and HuffmanOnly do no match search: the shortcut changes nothing.
func TestSkipIncompressibleNoSearchLevels(t *testing.T) {
	src := randData(44, 200<<10)
	for _, mk := range []func() *Compressor{
		func() *Compressor { return mustCompressor(t, 0) },
		NewHuffmanOnlyCompressor,
	} {
		var outs [2][]byte
		for i, on := range []bool{false, true} {
			c := mk()
			c.SetSkipIncompressible(on)
			if c.SkipIncompressible() != on {
				t.Fatalf("SkipIncompressible() = %v, want %v", c.SkipIncompressible(), on)
			}
			dst := make([]byte, c.CompressBound(len(src)))
			outs[i] = dst[:c.Compress(dst, src)]
			if st := skipStatsOf(c); st.skipped != 0 || st.probes != 0 {
				t.Fatalf("level %d: probed %d times, skipped %d bytes", c.Level(), st.probes, st.skipped)
			}
		}
		if !bytes.Equal(outs[0], outs[1]) {
			t.Fatalf("level %d: output differs with the shortcut on", mk().Level())
		}
	}
}

// The shortcut through CompressChunk: with and without history, final and
// not, matches into a history before a skipped run, and the chunks of a
// stream concatenated decode to the whole input.
func TestSkipIncompressibleChunks(t *testing.T) {
	text := corpusCase(t, "size-text/1048576")
	rnd := randData(45, 300<<10)
	data := cat(text[:50<<10], rnd[:100<<10], text[:20<<10], rnd[100<<10:], text[300<<10:400<<10])
	d := NewDecompressor()
	var buf []byte
	for l := 1; l <= 12; l++ {
		if testing.Short() && l != 1 && l != 4 && l != 7 && l != 11 {
			continue
		}
		for _, step := range []int{len(data), 64<<10 + 7, 100 << 10} {
			c := mustCompressor(t, l)
			c.SetSkipIncompressible(true)
			var stream []byte
			for p := 0; p < len(data); p += step {
				end := min(p+step, len(data))
				dst := make([]byte, c.CompressChunkBound(end-p))
				n := c.CompressChunk(dst, data[max(0, p-matchfinderWindowSize):p], data[p:end], end == len(data))
				if n == 0 {
					t.Fatalf("level %d step %d: chunk at %d does not fit its bound", l, step, p)
				}
				stream = append(stream, dst[:n]...)
			}
			if skipStatsOf(c).skipped == 0 {
				t.Fatalf("level %d step %d: nothing skipped", l, step)
			}
			roundTrip(t, d, fmt.Sprintf("level %d step %d", l, step), data, stream, &buf)
		}
	}
}

// On compressible inputs the shortcut changes nothing: every generated
// corpus case at every level gives the shortcut-off output (which the
// differential tests compare with libdeflate), unless the shortcut stored
// some of it (random data, or random parts of it:
// TestSkipIncompressibleFiresOnlyOnIncompressible), and then the ratio is
// essentially the same.
func TestSkipIncompressibleCompressibleIdentical(t *testing.T) {
	for _, cs := range deflatetest.Cases(testing.Short()) {
		for l := 1; l <= 12; l++ {
			on, st := quickCompress(t, l, true, cs.Data)
			off, _ := quickCompress(t, l, false, cs.Data)
			if st.skipped == 0 {
				if !bytes.Equal(on, off) {
					t.Fatalf("%s level %d: nothing skipped, yet the output differs", cs.Name, l)
				}
				continue
			}
			if len(on) > skipSizeLimit(len(off), st) {
				t.Fatalf("%s level %d: %d bytes with the shortcut, %d without", cs.Name, l, len(on), len(off))
			}
		}
	}
}

// The C comparison with the shortcut on: every generated corpus case (and
// Silesia's xml, all of Silesia without -short) at every level against
// libdeflate. The output must be libdeflate's wherever the shortcut stored
// nothing; where it stored something it must decode, and be essentially
// libdeflate's size. (With the shortcut off, the existing differential
// tests compare everything, random data included.)
func TestSkipIncompressibleMatchLibdeflate(t *testing.T) {
	creftest.LDBin(t)
	d := NewDecompressor()
	var buf []byte
	check := func(name string, l int, src []byte) {
		want := creftest.LDCompress(t, src, l, creftest.LDRaw)
		got, st := skipCompress(t, l, true, src)
		if st.skipped == 0 {
			if !bytes.Equal(got, want) {
				t.Fatalf("%s level %d: nothing skipped, yet go %d bytes != libdeflate %d bytes", name, l, len(got),
					len(want))
			}
			return
		}
		roundTrip(t, d, fmt.Sprintf("%s level %d", name, l), src, got, &buf)
		if len(got) > skipSizeLimit(len(want), st) {
			t.Fatalf("%s level %d: %d bytes with the shortcut, libdeflate %d", name, l, len(got), len(want))
		}
		t.Logf("%s level %d: stored %d of %d bytes in %d runs; %d bytes, libdeflate %d", name, l, st.skipped,
			len(src), st.runs, len(got), len(want))
	}
	for _, cs := range deflatetest.Cases(true) {
		for l := 1; l <= 12; l++ {
			check(cs.Name, l, cs.Data)
		}
	}
	for _, f := range deflatetest.Silesia(t) {
		if testing.Short() && f.Name != "xml" {
			continue
		}
		data := f.Load(t)
		for _, l := range []int{1, 6, 9} {
			check(f.Name, l, data)
		}
	}
}

// checkFiresOnlyOnIncompressible checks the estimate at every step-th
// block start of data: wherever it fires, libdeflate (levels 1 and 6,
// compressing the run in 64 KiB pieces, each with the 32 KiB before it as
// history) must not compress the whole run, nor any piece, by more than 1%
// plus 32 bytes (block headers). Probing resumes after the
// run. It returns the number of runs found.
func checkFiresOnlyOnIncompressible(t *testing.T, c *Compressor, name string, data []byte, step int) int {
	t.Helper()
	runs := 0
	var dst []byte
	for p := 0; p+skipSegmentLen <= len(data); p += step {
		c.resetSkip() // each start on its own: no backoff, no cached run
		e := c.incompressibleEnd(data, p)
		if e == p {
			continue
		}
		runs++
		for _, l := range []int{1, 6} {
			total := 0
			for a := p; a < e; a += 64 << 10 {
				b := min(a+64<<10, e)
				ref := mustCompressor(t, l)
				if need := ref.CompressChunkBound(b - a); len(dst) < need {
					dst = make([]byte, need)
				}
				n := ref.CompressChunk(dst, data[max(0, a-matchfinderWindowSize):a], data[a:b], true)
				if n < (b-a)-(b-a)/100-32 {
					t.Fatalf("%s: run %d..%d stored, of which level %d compresses %d..%d to %d bytes", name, p, e,
						l, a, b, n)
				}
				total += n
			}
			if total < (e-p)-(e-p)/100-32 {
				t.Fatalf("%s: run %d..%d stored, which level %d compresses to %d bytes", name, p, e, l, total)
			}
		}
		p = e - e%step
	}
	return runs
}

// The estimate fires only on data that libdeflate cannot compress by more
// than 1%: at every 1 KiB block start of every generated corpus case, and
// every 4 KiB block start of Silesia (with -short: every 64 KiB of xml,
// x-ray and mozilla). Probed directly like this, it fires in Silesia only
// in mozilla and samba, tar files that hold already-compressed members
// (and in both, in whole-file compression, the backoff after nearby
// failures keeps it from storing anything: TestSkipIncompressibleThreshold).
func TestSkipIncompressibleFiresOnlyOnIncompressible(t *testing.T) {
	c := mustCompressor(t, 6)
	c.SetSkipIncompressible(true)
	for _, cs := range deflatetest.Cases(testing.Short()) {
		checkFiresOnlyOnIncompressible(t, c, cs.Name, cs.Data, 1024)
	}
	step := 4096
	if testing.Short() {
		step = 64 << 10
	}
	for _, f := range deflatetest.Silesia(t) {
		if testing.Short() && f.Name != "xml" && f.Name != "x-ray" && f.Name != "mozilla" {
			continue
		}
		runs := checkFiresOnlyOnIncompressible(t, c, f.Name, f.Load(t), step)
		if want := f.Name == "mozilla" || f.Name == "samba"; (runs != 0) != want && (!testing.Short() || runs != 0) {
			t.Errorf("%s: %d incompressible runs found (some expected: %v)", f.Name, runs, want)
		}
		t.Logf("%s: %d incompressible runs found", f.Name, runs)
	}
}

// The threshold's measurements (logged): for each Silesia file, how many
// 4 KiB-aligned block starts fire when probed directly, and the output
// with the shortcut on and off at levels 1 and 6, which is identical for
// every file (nothing is stored). Not run with -short.
func TestSkipIncompressibleThreshold(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	c := mustCompressor(t, 6)
	c.SetSkipIncompressible(true)
	for _, f := range deflatetest.Silesia(t) {
		data := f.Load(t)
		fires := 0
		for p := 0; p+skipSegmentLen <= len(data); p += 4096 {
			c.resetSkip()
			if c.incompressibleEnd(data, p) != p {
				fires++
			}
		}
		line := fmt.Sprintf("%s: fires at %d of %d block starts;", f.Name, fires, len(data)/4096)
		for _, l := range []int{1, 6} {
			on, st := quickCompress(t, l, true, data)
			off, _ := quickCompress(t, l, false, data)
			if st.skipped != 0 || !bytes.Equal(on, off) {
				t.Errorf("%s level %d: stored %d bytes; %d bytes with the shortcut, %d without (equal %v)",
					f.Name, l, st.skipped, len(on), len(off), bytes.Equal(on, off))
			}
			mb := float64(len(data)) / (1 << 20)
			line += fmt.Sprintf(" | L%d stored %d in %d runs, %d bytes vs %d (%+.4f%%); per MiB: %.1f probes, "+
				"%.2f stage 2, %.2f failed", l, st.skipped, st.runs, len(on), len(off),
				100*float64(len(on)-len(off))/float64(len(off)), float64(st.probes)/mb, float64(st.stage2)/mb,
				float64(st.fails)/mb)
		}
		t.Log(line)
	}
}

// skipRecords returns n bytes (after a random prefix of off bytes) of
// size-byte records: the first half of each record random, the second half
// a copy of the previous record's bytes shift..shift+size/2. Such data is
// half repeats at a fixed distance, a layout under which any position-based
// sample (every k-th position) sees the same bytes of every record.
func skipRecords(seed uint64, n, size, shift, off int) []byte {
	b := randData(seed, off)
	r := randData(seed+1, n)
	half := size / 2
	for len(b) < off+n {
		rec := len(b)
		b = append(b, r[(rec-off)%(n-half):(rec-off)%(n-half)+half]...)
		if rec-off >= size {
			b = append(b, b[rec-size+shift:rec-size+shift+half]...)
		} else {
			b = append(b, r[:half]...)
		}
	}
	return b[:off+n]
}

// Fixed-size records with repeats at a fixed distance (every record size,
// copy shift and start offset) are compressible, and the shortcut must
// leave their size alone (the first version's every-16th-position sample
// stored a 16-byte record layout whole, +75%).
func TestSkipIncompressibleRecords(t *testing.T) {
	levels := []int{1, 6, 9, 12}
	n := 128 << 10
	if testing.Short() {
		levels = []int{1, 6}
	}
	for _, size := range []int{8, 12, 16, 24, 32, 48, 64, 100, 4096} {
		offsets := []int{0, 1, 3, size / 4, size / 2, size - 1}
		if size <= 32 && !testing.Short() {
			offsets = offsets[:0]
			for o := range size {
				offsets = append(offsets, o)
			}
		}
		for _, shift := range []int{0, size / 4} {
			for _, off := range offsets {
				src := skipRecords(uint64(size*1000+off), n, size, shift, off)
				for _, l := range levels {
					on, st := quickCompress(t, l, true, src)
					off2, _ := quickCompress(t, l, false, src)
					if len(on) > len(off2)+len(off2)/1000+64 {
						t.Fatalf("records %d shift %d offset %d level %d: %d bytes with the shortcut (%d stored), "+
							"%d without", size, shift, off, l, len(on), st.skipped, len(off2))
					}
				}
			}
		}
	}
}

// skipAvoiding returns n uniform-looking bytes built so that no position
// is in the content sample ((b[i] ^ b[i+1]) & 15 is never skipSampleVal):
// data made to evade it.
func skipAvoiding(seed uint64, n int) []byte {
	r := randData(seed, 2*n+16)
	b := make([]byte, 0, n)
	b = append(b, r[0])
	for _, x := range r[1:] {
		if len(b) == n {
			break
		}
		if (b[len(b)-1]^x)&(skipSampleRate-1) != skipSampleVal {
			b = append(b, x)
		}
	}
	for len(b) < n { // (practically never: 15 of 16 bytes are kept)
		b = append(b, b[len(b)-1])
	}
	return b
}

// Data built to evade the content sample (TestSkipIncompressibleRecords'
// layouts are not built that way): repeated blocks and periods, and short
// strings copied a little or a lot later, with and without a random lead
// that starts a run first. The sample sees no repeats there, so the
// sample-rate check must count them exactly; the shortcut must leave the
// size alone (the version without the check stored them whole, +55% to
// +718%).
func TestSkipIncompressibleEvasive(t *testing.T) {
	const n = 512 << 10
	levels := []int{1, 6, 9, 12}
	if testing.Short() {
		levels = []int{1, 6}
	}
	var cases []deflatetest.Case
	for _, p := range []int{3000, 5000, 9000, 17000} {
		base := skipAvoiding(uint64(p), p)
		cases = append(cases, deflatetest.Case{Name: fmt.Sprintf("period-%d", p), Data: bytes.Repeat(base, n/p+1)[:n]})
	}
	for _, l := range []int{16, 32, 64} {
		for _, d := range []int{2000, 20000} {
			b := skipAvoiding(uint64(l*100000+d), n)
			for i := d; i+l <= n; i += 3 * l {
				copy(b[i:i+l], b[i-d:i-d+l])
			}
			cases = append(cases, deflatetest.Case{Name: fmt.Sprintf("copies-%d-at-%d", l, d), Data: b})
		}
	}
	lead := randData(77, 64<<10)
	for _, cs := range cases {
		for _, withLead := range []bool{false, true} {
			src, name := cs.Data, cs.Name
			if withLead {
				src, name = cat(lead, cs.Data), cs.Name+"-after-random"
			}
			for _, l := range levels {
				on, st := quickCompress(t, l, true, src)
				off, _ := quickCompress(t, l, false, src)
				if len(on) > len(off)+len(off)/200+64 {
					t.Fatalf("%s level %d: %d bytes with the shortcut (%d stored), %d without", name, l, len(on),
						st.skipped, len(off))
				}
			}
		}
	}
}

// The near-optimal parser primes a skipped run's last window into the
// binary trees from a position not already inserted (after a block split
// rewind the parser is past the block start) and within the window.
func TestSkipIncompressibleNearOptimalPrime(t *testing.T) {
	text := corpusCase(t, "size-text/1048576")
	calls := 0
	skipPrimeHook = func(p, inNext, inCurBase, end int) {
		calls++
		if p < inNext || p < inCurBase || p-inCurBase > matchfinderWindowSize || p > end {
			t.Fatalf("prime from %d: next %d, base %d, run end %d", p, inNext, inCurBase, end)
		}
	}
	defer func() { skipPrimeHook = nil }()
	mixes := 100
	if testing.Short() {
		mixes = 15
	}
	d := NewDecompressor()
	var buf []byte
	for m := range mixes {
		r := randData(uint64(m), 8)
		var src []byte
		for k := 0; k < 4; k++ {
			tl := 2000 + int(r[k])*300
			rl := 17000 + int(r[k+4])*400
			src = append(src, text[m*1000+k*5000:][:tl]...)
			src = append(src, randData(uint64(m*10+k), rl)...)
		}
		src = append(src, text[:30000]...)
		for _, l := range []int{10, 12} {
			if testing.Short() && l == 12 {
				continue
			}
			out, _ := quickCompress(t, l, true, src)
			roundTrip(t, d, fmt.Sprintf("mix %d level %d", m, l), src, out, &buf)
		}
	}
	if calls == 0 {
		t.Fatal("no run was stored")
	}
}

// The size change of text/random mixes (four text pieces of 1..21 KiB,
// each followed by 16..41 KiB of random bytes) is bounded by the per-run
// noise skipRunNoise (block boundaries moved by a run), and logged: the
// worst relative change and the worst change per run.
func TestSkipIncompressibleBoundaryNoise(t *testing.T) {
	text := corpusCase(t, "size-text/1048576")
	mixes := 300
	if testing.Short() {
		mixes = 30
	}
	worst := map[int]float64{}
	perRun := map[int]int{}
	for m := range mixes {
		r := randData(uint64(m)+9000, 16)
		var src []byte
		for k := 0; k < 4; k++ {
			src = append(src, text[(m*7919+k*3001)%500000:][:1000+int(r[k])*80]...)
			src = append(src, randData(uint64(m*10+k)+9000, 16384+int(r[k+4])*100)...)
		}
		src = append(src, text[600000:][:5000+int(r[9])*100]...)
		for _, l := range []int{1, 6, 10} {
			on, st := quickCompress(t, l, true, src)
			off, _ := quickCompress(t, l, false, src)
			if len(on) > skipSizeLimit(len(off), st) {
				t.Fatalf("mix %d level %d: %d bytes with the shortcut (%d runs, %d stored), %d without", m, l,
					len(on), st.runs, st.skipped, len(off))
			}
			worst[l] = max(worst[l], 100*float64(len(on)-len(off))/float64(len(off)))
			if st.runs > 0 {
				perRun[l] = max(perRun[l], (len(on)-len(off))/st.runs)
			}
		}
	}
	t.Logf("worst size change in %% by level: %v; in bytes per run: %v", worst, perRun)
}

// The shortcut turned on, then off again on the same Compressor: the
// output is libdeflate's again (Compress and CompressChunk).
func TestSkipIncompressibleOnThenOff(t *testing.T) {
	creftest.LDBin(t)
	src := cat(corpusCase(t, "text"), randData(47, 200<<10), corpusCase(t, "text"))
	for _, l := range []int{1, 6, 10} {
		want := creftest.LDCompress(t, src, l, creftest.LDRaw)
		c := mustCompressor(t, l)
		dst := make([]byte, c.CompressChunkBound(len(src)))
		c.SetSkipIncompressible(true)
		on := append([]byte(nil), dst[:c.Compress(dst, src)]...)
		if bytes.Equal(on, want) {
			t.Fatalf("level %d: the shortcut did not change the output", l)
		}
		c.SetSkipIncompressible(false)
		if got := dst[:c.Compress(dst, src)]; !bytes.Equal(got, want) {
			t.Fatalf("level %d: Compress after turning the shortcut off is not libdeflate's", l)
		}
		if got := dst[:c.CompressChunk(dst, nil, src, true)]; !bytes.Equal(got, want) {
			t.Fatalf("level %d: CompressChunk after turning the shortcut off is not libdeflate's", l)
		}
	}
}

// The counters behind the speed (logged): stage 1 probes, stage 2
// evaluations and failures per MiB for Silesia's mozilla, mr and x-ray and
// for random data, at levels 1 and 6. Not run with -short.
func TestSkipIncompressibleWork(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	inputs := []deflatetest.File{}
	for _, f := range deflatetest.Silesia(t) {
		if f.Name == "mozilla" || f.Name == "mr" || f.Name == "x-ray" {
			inputs = append(inputs, f)
		}
	}
	report := func(name string, data []byte) {
		mb := float64(len(data)) / (1 << 20)
		line := name + ":"
		for _, l := range []int{1, 6} {
			_, st := quickCompress(t, l, true, data)
			line += fmt.Sprintf(" | L%d per MiB: %.1f probes, %.2f stage 2, %.2f failed, %.2f runs, %.1f%% stored", l,
				float64(st.probes)/mb, float64(st.stage2)/mb, float64(st.fails)/mb, float64(st.runs)/mb,
				100*float64(st.skipped)/float64(len(data)))
		}
		t.Log(line)
	}
	for _, f := range inputs {
		report(f.Name, f.Load(t))
	}
	report("random-16MiB", randData(48, 16<<20))
	chunk := randData(49, 30<<10)
	report("repeat-30KiB-random", bytes.Repeat(chunk, 64))
}

// Fuzz round trip with the shortcut on: the input is the fuzz data with a
// random run of up to 64 KiB spliced into it, compressed whole (and into a
// buffer one byte too short) and as two CompressChunk calls split at cut,
// the first not final, the second with the first as history.
func FuzzSkipIncompressibleRoundTrip(f *testing.F) {
	f.Add([]byte("hello hello hello hello"), uint8(1), uint16(20000), uint16(5), uint32(7000))
	f.Add(bytes.Repeat([]byte("abcdefgh"), 4000), uint8(6), uint16(40000), uint16(100), uint32(30000))
	f.Add(randData(46, 5000), uint8(10), uint16(65535), uint16(0), uint32(0))
	d := NewDecompressor()
	var buf []byte
	var cs [13]*Compressor // one per level, reused across inputs
	f.Fuzz(func(t *testing.T, data []byte, level uint8, rndLen, at uint16, cut uint32) {
		l := int(level)%12 + 1
		r := randData(uint64(rndLen)*31+uint64(at), int(rndLen))
		p := min(int(at), len(data))
		src := cat(data[:p], r, data[p:])
		if cs[l] == nil {
			cs[l] = mustCompressor(t, l)
			cs[l].SetSkipIncompressible(true)
		}
		c := cs[l]
		dst := make([]byte, c.CompressBound(len(src)))
		n := c.Compress(dst, src)
		if n == 0 {
			t.Fatalf("level %d: CompressBound buffer too small", l)
		}
		roundTrip(t, d, fmt.Sprintf("level %d", l), src, dst[:n], &buf)
		if m := c.Compress(dst[:n-1], src); m != 0 {
			t.Fatalf("level %d: one byte short gave %d", l, m)
		}
		k := int(cut) % (len(src) + 1)
		var stream []byte
		for i, part := range [][2]int{{0, k}, {k, len(src)}} {
			out := make([]byte, c.CompressChunkBound(part[1]-part[0]))
			m := c.CompressChunk(out, src[max(0, part[0]-matchfinderWindowSize):part[0]], src[part[0]:part[1]], i == 1)
			if m == 0 {
				t.Fatalf("level %d: chunk %d does not fit its bound", l, i)
			}
			if i == 1 && m > 1 {
				if c.CompressChunk(out[:m-1], src[max(0, k-matchfinderWindowSize):k], src[k:], true) != 0 {
					t.Fatalf("level %d: final chunk one byte short did not fail", l)
				}
				m = c.CompressChunk(out, src[max(0, k-matchfinderWindowSize):k], src[k:], true)
			}
			stream = append(stream, out[:m]...)
		}
		roundTrip(t, d, fmt.Sprintf("level %d chunks at %d", l, k), src, stream, &buf)
	})
}
