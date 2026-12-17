package deflate

import (
	"bytes"
	"errors"
	"testing"
)

func huffTrain(t testing.TB, gen func(seed uint64, n int) []byte) *HuffmanTable {
	t.Helper()
	var samples [][]byte
	for i := range uint64(40) {
		samples = append(samples, gen(900+i, 600+int(i)*200))
	}
	h, err := TrainHuffmanTable(samples)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// usesTable reports whether stream starts with h's block header (that of a
// final block, or of another).
func usesTable(h *HuffmanTable, stream []byte) bool {
	return len(stream) > h.headerLen && stream[0]|1 == h.header[0] && bytes.Equal(stream[1:h.headerLen], h.header[1:h.headerLen])
}

// Every input decodes, with a table of similar data, one of other data and
// an adaptive one, stays within the bound, and with a set table the output
// depends on the input only.
func TestHuffmanTableRoundTrip(t *testing.T) {
	js, words := huffTrain(t, jsonLike), huffTrain(t, fsWords)
	for name, set := range map[string]func(c *Compressor){
		"json":     func(c *Compressor) { c.SetHuffmanTable(js) },
		"words":    func(c *Compressor) { c.SetHuffmanTable(words) },
		"adaptive": func(c *Compressor) { c.SetAdaptiveHuffman(true) },
	} {
		c := mustCompressor(t, 1)
		set(c)
		used := 0
		for i, in := range fsInputs() {
			got := compressAt(t, c, in)
			if err := checkDecode(t, got, in); err != nil {
				t.Fatalf("%s case %d (%d bytes): %v", name, i, len(in), err)
			}
			if usesTable(&c.huff.table, got) {
				used++
			}
			if name != "adaptive" {
				fresh := mustCompressor(t, 1)
				set(fresh)
				if !bytes.Equal(got, compressAt(t, fresh, in)) {
					t.Fatalf("%s case %d (%d bytes): differs from a fresh compressor's output", name, i, len(in))
				}
			}
		}
		if name != "adaptive" && used == 0 {
			t.Errorf("%s: table never used", name)
		}
	}
}

// Similar data uses the table, and other data, short inputs, long inputs
// and random data get the output without one.
func TestHuffmanTableUse(t *testing.T) {
	h := huffTrain(t, jsonLike)
	c, plain, untuned := mustCompressor(t, 1), fsCompressor(t), mustCompressor(t, 1)
	c.SetHuffmanTable(h)
	for _, tc := range []struct {
		name string
		in   []byte
		want bool
	}{
		{"json", jsonLike(1, 4000), true},
		{"shortest", jsonLike(2, huffMinBlock), true},
		{"too short", jsonLike(2, huffMinBlock-1), false},
		{"short", jsonLike(2, 100), false},
		{"longest", jsonLike(3, smallInputMax), true},
		{"random", randData(4, 4000), false},
		{"other", fsWords(5, 4000), false},
	} {
		got := compressAt(t, c, tc.in)
		if usesTable(h, got) != tc.want {
			t.Errorf("%s: table used %v, want %v", tc.name, !tc.want, tc.want)
		}
		// Below huffMinBlock not even the search changes.
		ref := plain
		if len(tc.in) < huffMinBlock {
			ref = untuned
		}
		if !tc.want && !bytes.Equal(got, compressAt(t, ref, tc.in)) {
			t.Errorf("%s: output differs from the one without a table", tc.name)
		}
	}

	in := jsonLike(1, 4000)
	c.SetHuffmanTable(nil)
	c.SetSmallInputTuning(true)
	if !bytes.Equal(compressAt(t, c, in), compressAt(t, plain, in)) {
		t.Error("output still differs after SetHuffmanTable(nil)")
	}
	c.SetHuffmanTable(new(HuffmanTable))
	if c.huff != nil {
		t.Error("an empty table is not off")
	}
	// Above 64 KiB nothing changes, with the tuning off (libdeflate's output)
	// or on, and the adaptive table learns nothing.
	for _, tuning := range []bool{false, true} {
		ref := mustCompressor(t, 1)
		ref.SetSmallInputTuning(tuning)
		set, adaptive := mustCompressor(t, 1), mustCompressor(t, 1)
		set.SetSmallInputTuning(tuning)
		adaptive.SetSmallInputTuning(tuning)
		set.SetHuffmanTable(h)
		adaptive.SetAdaptiveHuffman(true)
		for _, n := range []int{smallInputMax + 1, 100000, 140000, 300000} {
			in := jsonLike(uint64(n), n)
			want := compressAt(t, ref, in)
			for i, c := range []*Compressor{set, adaptive} {
				if !bytes.Equal(compressAt(t, c, in), want) || !bytes.Equal(c.AppendCompress(nil, in), want) {
					t.Errorf("%d bytes, tuning %v, case %d: affected", n, tuning, i)
				}
			}
		}
		if adaptive.huff.freqs != (deflateFreqs{}) {
			t.Error("learnt from a long input")
		}
	}
	for _, level := range []int{0, 2, 6, 12} {
		c, plain := mustCompressor(t, level), mustCompressor(t, level)
		c.SetHuffmanTable(h)
		if !bytes.Equal(compressAt(t, c, in), compressAt(t, plain, in)) {
			t.Errorf("level %d is affected", level)
		}
	}
}

// Output buffers of every size from a few bytes to past the bound: 0, or a
// valid stream, and the table's one whenever there is room for it. Small
// ones go through the scratch buffer. Nothing is written past the buffer.
func TestHuffmanTableOutputSpace(t *testing.T) {
	h := huffTrain(t, jsonLike)
	c := mustCompressor(t, 1)
	c.SetHuffmanTable(h)
	in := jsonLike(7, 2500)
	want := compressAt(t, c, in)
	if !usesTable(h, want) {
		t.Fatal("table not used")
	}
	// Exactly enough, also when the output ends at a byte boundary.
	for seed := range uint64(60) {
		in := jsonLike(seed, 2000)
		want := compressAt(t, c, in)
		dst := make([]byte, len(want))
		if n := c.Compress(dst, in); !bytes.Equal(dst[:n], want) {
			t.Fatalf("seed %d: another output into exactly %d bytes", seed, len(want))
		}
	}
	for n := range 2*len(in) + 600 {
		dst := bytes.Repeat([]byte{0xA5}, n+16)
		k := c.Compress(dst[:n:n], in)
		if n >= len(want) && !bytes.Equal(dst[:k], want) {
			t.Fatalf("dst of %d bytes: output differs (%d bytes, want %d)", n, k, len(want))
		}
		if k != 0 {
			if err := checkDecode(t, dst[:k], in); err != nil {
				t.Fatalf("dst of %d bytes: %v", n, err)
			}
		}
		if !bytes.Equal(dst[n:], bytes.Repeat([]byte{0xA5}, 16)) {
			t.Fatalf("dst of %d bytes: written past the end", n)
		}
	}
}

// Several blocks with the table: the sequence store fills, so the first block
// is not the last, and the second does not start at a byte boundary.
func TestHuffmanTableBlocks(t *testing.T) {
	var samples [][]byte
	for seed := range uint64(8) {
		samples = append(samples, fsWords(50+seed, huffTrainMax))
	}
	h, err := TrainHuffmanTable(samples)
	if err != nil {
		t.Fatal(err)
	}
	c := mustCompressor(t, 1)
	c.SetHuffmanTable(h)
	for seed := range uint64(8) {
		in := fsWords(50+seed, smallInputMax)
		got := compressAt(t, c, in)
		if !usesTable(h, got) || got[0]&1 != 0 {
			t.Fatalf("seed %d: the first block is not a non-final one with the table", seed)
		}
		if err := checkDecode(t, got, in); err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
	}
}

// writeHeader writes what writeDynamicHeader does, from any bit position.
func TestHuffmanTableHeader(t *testing.T) {
	h := huffTrain(t, jsonLike)
	ref := new(Compressor)
	ref.codes = h.codes
	ref.precomputeHuffmanHeader()
	for bitcount := range uint(8) {
		for _, final := range []bool{false, true} {
			var a, b outputBitstream
			a.init(make([]byte, 1024))
			b.init(make([]byte, 1024))
			a.addBits(1<<bitcount-1, bitcount)
			b.addBits(1<<bitcount-1, bitcount)
			h.writeHeader(&a, final)
			ref.writeDynamicHeader(&b, final)
			if a.next != b.next || a.bitbuf != b.bitbuf || a.bitcount != b.bitcount || !bytes.Equal(a.out[:a.next], b.out[:b.next]) {
				t.Fatalf("at bit %d, final %v: differs from writeDynamicHeader's", bitcount, final)
			}
		}
	}
}

// The adaptive table gets used on data of one kind, follows a change of the
// kind, and mostly stays out of the way if every input is of another kind.
func TestAdaptiveHuffman(t *testing.T) {
	c := mustCompressor(t, 1)
	c.SetAdaptiveHuffman(true)
	plain := fsCompressor(t)
	run := func(gen func(i uint64) []byte) (used, size, plainSize int) {
		for i := range uint64(400) {
			in := gen(i)
			got := compressAt(t, c, in)
			if err := checkDecode(t, got, in); err != nil {
				t.Fatal(err)
			}
			if p := compressAt(t, plain, in); !bytes.Equal(got, p) {
				used++
				plainSize += len(p)
			} else {
				plainSize += len(got)
			}
			size += len(got)
		}
		return
	}
	json := func(i uint64) []byte { return jsonLike(i, 1000+int(i)*10) }
	other := func(i uint64) []byte { return structuredInput(i, 1000+int(i)*10) }
	for _, k := range []struct {
		name string
		gen  func(uint64) []byte
	}{{"json", json}, {"words", func(i uint64) []byte { return fsWords(i/100, 1000+int(i)*10) }}, {"json again", json}} {
		used, size, plainSize := run(k.gen)
		t.Logf("%s: table used for %d of 400, %d bytes, %d without", k.name, used, size, plainSize)
		if k.name != "words" && used < 300 {
			t.Errorf("%s: table used for only %d of 400", k.name, used)
		}
		if size > plainSize+plainSize/8 {
			t.Errorf("%s: %d bytes, %d without a table", k.name, size, plainSize)
		}
	}
	used, size, plainSize := run(func(i uint64) []byte {
		switch i % 3 {
		case 0:
			return json(i)
		case 1:
			return other(i)
		}
		return fsWords(i, 3000)
	})
	t.Logf("mixed: table used for %d of 400, %d bytes, %d without", used, size, plainSize)
	if size > plainSize+plainSize/8 {
		t.Errorf("mixed: %d bytes, %d without a table", size, plainSize)
	}
}

// A loaded table may claim any cost, which turns off the comparison with the
// training data. The output still stays within the bound, also in a larger
// buffer.
func TestHuffmanTableBound(t *testing.T) {
	h := huffTrain(t, jsonLike)
	h.litCost, h.matchCost = huffMaxCost, huffMaxCost
	h, err := ParseHuffmanTable(h.Append(nil))
	if err != nil {
		t.Fatal(err)
	}
	c := mustCompressor(t, 1)
	c.SetHuffmanTable(h)
	in := randData(1, 8000)
	copy(in[7000:], in[:600]) // enough matches to try the table
	dst := make([]byte, 4*len(in))
	n := c.Compress(dst, in)
	if n > c.CompressBound(len(in)) {
		t.Fatalf("%d bytes for %d, more than the bound", n, len(in))
	}
	if err := checkDecode(t, dst[:n], in); err != nil {
		t.Fatal(err)
	}
}

// The adaptive table is renewed every huffRenewBlocks blocks.
func TestAdaptiveHuffmanRenewal(t *testing.T) {
	c := mustCompressor(t, 1)
	c.SetAdaptiveHuffman(true)
	last, since, renewed := HuffmanTable{}, 0, 0
	for i := range uint64(10 * huffRenewBlocks) {
		compressAt(t, c, jsonLike(i, 6000))
		if since++; c.huff.table != last {
			last, since = c.huff.table, 0
			renewed++
		}
		if since > huffRenewBlocks {
			t.Fatalf("block %d: the same table for %d blocks", i, since)
		}
	}
	if renewed > 30 {
		t.Errorf("table made %d times in %d blocks", renewed, 10*huffRenewBlocks)
	}
}

// A dst that is too small does not change what the adaptive table learnt.
func TestAdaptiveHuffmanShortBuffer(t *testing.T) {
	c := mustCompressor(t, 1)
	c.SetAdaptiveHuffman(true)
	for i := range uint64(3 * huffRenewBlocks) { // in all states: table due, in use
		// Every third input does not suit the table; every fifth has
		// several blocks.
		in := jsonLike(i, 4000)
		if i%3 == 2 {
			in = fsWords(i, 4000)
		}
		if i%5 == 4 {
			in = fsWords(i, smallInputMax)
		}
		get := func() huffLearnt { return c.huff.huffLearnt }
		before := get()
		need := len(compressAt(t, sameAdaptive(t, c), in))
		for _, n := range []int{50, 100, 400, need / 2, need - 1} {
			if c.Compress(make([]byte, n), in) != 0 {
				// One byte less than the table's output can fit with
				// the block's own codes.
				if n == need-1 {
					continue
				}
				t.Fatalf("input %d: %d of %d bytes fitted", i, n, need)
			}
			if get() != before {
				t.Fatalf("input %d: a dst of %d bytes changed the state", i, n)
			}
		}
		compressAt(t, c, in)
	}
}

// sameAdaptive returns a compressor with the adaptive state of c.
func sameAdaptive(t *testing.T, c *Compressor) *Compressor {
	d := mustCompressor(t, 1)
	d.SetAdaptiveHuffman(true)
	*d.huff = *c.huff
	return d
}

// One symbol with nearly all the weight, for as long as the sums take to
// settle: they stay within what the code builder can take, and the symbol
// keeps the shortest codeword.
func TestAdaptiveHuffmanDominantSymbol(t *testing.T) {
	var h huffState
	c := mustCompressor(t, 1)
	var f deflateFreqs
	f.litlen['a'], f.litlen['b'], f.offset[3], f.offset[4] = 1000, 10, 1000, 10
	for range 200 {
		h.freqs.decay()
		h.freqs.add(&f)
	}
	for _, n := range append(h.freqs.litlen[:], h.freqs.offset[:]...) {
		if n >= 1<<22 {
			t.Fatalf("a sum of %d", n)
		}
	}
	h.table.build(c, &h.freqs)
	if a, o := h.table.codes.lens['a'], h.table.codes.lens[lensOffsetStart+3]; a != 1 || o != 1 {
		t.Fatalf("codewords of %d and %d bits, want 1", a, o)
	}
}

func TestHuffmanTableEncoding(t *testing.T) {
	for _, gen := range []func(uint64, int) []byte{jsonLike, fsWords, structuredInput} {
		h := huffTrain(t, gen)
		b := h.Append(nil)
		if len(b) != huffEncodedSize {
			t.Fatalf("%d bytes, want %d", len(b), huffEncodedSize)
		}
		got, err := ParseHuffmanTable(b)
		if err != nil {
			t.Fatal(err)
		}
		if *got != *h {
			t.Fatal("decoded table differs")
		}
		for n := range b {
			if _, err := ParseHuffmanTable(b[:n]); !errors.Is(err, ErrBadHuffmanTable) {
				t.Fatalf("%d bytes: %v", n, err)
			}
		}
		// A changed codeword length makes the code incomplete or too large.
		for i := len(huffMagic) + 8; i < len(b); i++ {
			for bit := range 8 {
				x := bytes.Clone(b)
				x[i] ^= 1 << bit
				if _, err := ParseHuffmanTable(x); !errors.Is(err, ErrBadHuffmanTable) {
					t.Fatalf("byte %d bit %d changed: %v", i, bit, err)
				}
			}
		}
	}
	if _, err := ParseHuffmanTable(new(HuffmanTable).Append(nil)); !errors.Is(err, ErrBadHuffmanTable) {
		t.Fatalf("empty table: %v", err)
	}
}

func TestTrainHuffmanTable(t *testing.T) {
	for name, samples := range map[string][][]byte{
		"none":   nil,
		"short":  {jsonLike(1, huffMinBlock-1)},
		"random": {randData(1, 5000)},
	} {
		if _, err := TrainHuffmanTable(samples); !errors.Is(err, ErrNoTrainingData) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Samples that are skipped change nothing, and the order does not matter.
	a, b := jsonLike(1, 5000), jsonLike(2, 200000)
	h1, err1 := TrainHuffmanTable([][]byte{a, b})
	h2, err2 := TrainHuffmanTable([][]byte{randData(3, 9000), b[:huffTrainMax], nil, a})
	if err1 != nil || err2 != nil || *h1 != *h2 {
		t.Fatalf("tables differ, or %v, %v", err1, err2)
	}
}

func TestHuffmanTableNoAllocs(t *testing.T) {
	h := huffTrain(t, jsonLike)
	in := jsonLike(1, 3000)
	for _, adaptive := range []bool{false, true} {
		c := mustCompressor(t, 1)
		c.SetHuffmanTable(h)
		if adaptive {
			c.SetAdaptiveHuffman(true)
		}
		dst := make([]byte, c.CompressBound(len(in)))
		if n := testing.AllocsPerRun(200, func() { c.Compress(dst, in) }); n != 0 {
			t.Errorf("adaptive %v: %v allocations", adaptive, n)
		}
	}
}

func FuzzHuffmanTable(f *testing.F) {
	f.Add([]byte("hello, hello, hello, world"), uint16(0))
	f.Add(jsonLike(1, 3000), uint16(0))
	f.Add(jsonLike(2, 900), uint16(400))
	f.Add(fsWords(2, 20000), uint16(0))
	f.Add(randData(3, 700), uint16(0))
	set, adaptive := mustCompressor(f, 1), mustCompressor(f, 1)
	set.SetHuffmanTable(huffTrain(f, jsonLike))
	adaptive.SetAdaptiveHuffman(true)
	f.Fuzz(func(t *testing.T, in []byte, size uint16) {
		for _, c := range []*Compressor{set, adaptive} {
			if err := checkDecode(t, compressAt(t, c, in), in); err != nil {
				t.Fatal(err)
			}
			dst := make([]byte, size)
			if n := c.Compress(dst, in); n != 0 {
				if err := checkDecode(t, dst[:n], in); err != nil {
					t.Fatal(err)
				}
			}
		}
	})
}

func FuzzParseHuffmanTable(f *testing.F) {
	f.Add(huffTrain(f, jsonLike).Append(nil))
	in := jsonLike(1, 3000)
	f.Fuzz(func(t *testing.T, b []byte) {
		h, err := ParseHuffmanTable(b)
		if err != nil {
			return
		}
		if !bytes.Equal(h.Append(nil), b) {
			t.Fatal("encoding differs")
		}
		c := mustCompressor(t, 1)
		c.SetHuffmanTable(h)
		if err := checkDecode(t, compressAt(t, c, in), in); err != nil {
			t.Fatal(err)
		}
	})
}
