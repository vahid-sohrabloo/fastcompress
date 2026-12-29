package deflate

import (
	"bytes"
	"testing"

	"github.com/vahid-sohrabloo/fastcompress/internal/guardmem"
)

// fsLoopAsm gives the Go loop's output and table, with and without
// Huffman tables (which stop the symbol counting), across the sequence
// store filling up (fsWords) and the segments of a large input.
func TestFsLoopAsmEquiv(t *testing.T) {
	// (Inputs above smallInputMax use the hash of 6 bytes, fsLoop6Asm.)
	ins := append(fsInputs(), jsonLike(5, 300000), fsWords(6, 200000), randData(7, 100000),
		append(fsWords(8, 70000), jsonLike(9, 70000)...), f2Words(10, 200000), structuredInput(11, 150000))
	var samples [][]byte
	for i := range 20 {
		samples = append(samples, jsonLike(uint64(100+i), 3000))
	}
	table, err := TrainHuffmanTable(samples)
	if err != nil {
		t.Fatal(err)
	}
	setups := map[string]func(c *Compressor){
		"plain":    func(c *Compressor) {},
		"table":    func(c *Compressor) { c.SetHuffmanTable(table) },
		"adaptive": func(c *Compressor) { c.SetAdaptiveHuffman(true) },
	}
	for name, setup := range setups {
		goC, asmC := fsCompressor(t), fsCompressor(t)
		setup(goC)
		setup(asmC)
		for i, in := range ins {
			var want, got []byte
			withDeflateAsm(false, func() { want = compressAt(t, goC, in) })
			withDeflateAsm(true, func() { got = compressAt(t, asmC, in) })
			if !bytes.Equal(got, want) {
				t.Fatalf("%s: input %d (%d bytes): assembly output differs", name, i, len(in))
			}
			if *goC.pf.fsTab != *asmC.pf.fsTab || goC.pf.fsBase != asmC.pf.fsBase {
				t.Fatalf("%s: input %d (%d bytes): tables differ", name, i, len(in))
			}
		}
	}
}

// f2LoopAsm gives the Go loop's output and table, across the sequence
// store filling up (f2Words, fsWords), long matches (whose positions are
// inserted in steps) and the segments of a large input.
func TestF2LoopAsmEquiv(t *testing.T) {
	ins := append(fsInputs(), jsonLike(5, 300000), fsWords(6, 200000), randData(7, 100000),
		append(fsWords(8, 70000), jsonLike(9, 70000)...), f2Words(10, 200000), structuredInput(11, 150000),
		bytes.Repeat([]byte("a long run of the same forty bytes here."), 5000),
		append(f2Words(12, 66000), bytes.Repeat([]byte{7}, 4000)...))
	goC, asmC := f2Compressor(t, 2), f2Compressor(t, 2)
	for i, in := range ins {
		var want, got []byte
		withDeflateAsm(false, func() { want = compressAt(t, goC, in) })
		withDeflateAsm(true, func() { got = compressAt(t, asmC, in) })
		if !bytes.Equal(got, want) {
			t.Fatalf("input %d (%d bytes): assembly output differs", i, len(in))
		}
		if *goC.pg.f2Tab != *asmC.pg.f2Tab || goC.pg.f2Base != asmC.pg.f2Base {
			t.Fatalf("input %d (%d bytes): tables differ", i, len(in))
		}
	}
}

// f3LoopAsm and f4LoopAsm give the Go loops' output and table, across the
// sequence store filling up (f2Words, fsWords), long matches (whose
// positions are inserted in steps), positions with two candidates and the
// segments of a large input.
func TestF3LoopAsmEquiv(t *testing.T) {
	ins := append(fsInputs(), jsonLike(5, 300000), fsWords(6, 200000), randData(7, 100000),
		append(fsWords(8, 70000), jsonLike(9, 70000)...), f2Words(10, 200000), structuredInput(11, 150000),
		bytes.Repeat([]byte("a long run of the same forty bytes here."), 5000),
		append(f2Words(12, 66000), bytes.Repeat([]byte{7}, 4000)...))
	for _, level := range []int{3, 4} {
		goC, asmC := f2Compressor(t, level), f2Compressor(t, level)
		for i, in := range ins {
			var want, got []byte
			withDeflateAsm(false, func() { want = compressAt(t, goC, in) })
			withDeflateAsm(true, func() { got = compressAt(t, asmC, in) })
			if !bytes.Equal(got, want) {
				t.Fatalf("level %d: input %d (%d bytes): assembly output differs", level, i, len(in))
			}
			if *goC.pg.f3Tab != *asmC.pg.f3Tab || goC.pg.f2Base != asmC.pg.f2Base {
				t.Fatalf("level %d: input %d (%d bytes): tables differ", level, i, len(in))
			}
		}
	}
}

// f5LoopAsm and f6LoopAsm give the Go loop's output and both tables,
// across the sequence store filling up (f2Words, fsWords), short matches
// (the lazy step and the check at their end), long matches (whose
// positions are inserted in steps), positions with two candidates and the
// segments of a large input.
func TestF5LoopAsmEquiv(t *testing.T) {
	ins := append(fsInputs(), jsonLike(5, 300000), fsWords(6, 200000), randData(7, 100000),
		append(fsWords(8, 70000), jsonLike(9, 70000)...), f2Words(10, 200000), structuredInput(11, 150000),
		bytes.Repeat([]byte("a long run of the same forty bytes here."), 5000),
		append(f2Words(12, 66000), bytes.Repeat([]byte{7}, 4000)...),
		append(fsWords(13, 40000), f2Words(14, 40000)...))
	for _, level := range []int{5, 6} {
		goC, asmC := f2Compressor(t, level), f2Compressor(t, level)
		for i, in := range ins {
			var want, got []byte
			withDeflateAsm(false, func() { want = compressAt(t, goC, in) })
			withDeflateAsm(true, func() { got = compressAt(t, asmC, in) })
			if !bytes.Equal(got, want) {
				t.Fatalf("level %d: input %d (%d bytes): assembly output differs", level, i, len(in))
			}
			if *goC.pg.f5Short != *asmC.pg.f5Short || *goC.pg.f5Long != *asmC.pg.f5Long || goC.pg.f2Base != asmC.pg.f2Base {
				t.Fatalf("level %d: input %d (%d bytes): tables differ", level, i, len(in))
			}
		}
	}
}

// The searches of the small-input tuning at levels 1 to 6 read nothing
// outside the input: it lies against a guard page (after its end, then
// before its start), and the output is the Go loops'. The inputs end at each
// distance from a match (one at the last position searched included) and
// from the place where the sequence store fills and the search resumes.
func TestSmallLoopAsmGuard(t *testing.T) {
	const maxIn = 300000
	after, before := guardmem.After(t, maxIn), guardmem.Before(t, maxIn)
	matches := func(out []byte) (n int) {
		bs, err := walkBlocks(out)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range bs {
			n += b.nmatch
		}
		return n
	}
	for level := 1; level <= 6; level++ {
		goC, asmC := f2Compressor(t, level), f2Compressor(t, level)
		run := func(in []byte) []byte {
			t.Helper()
			var want []byte
			withDeflateAsm(false, func() { want = compressAt(t, goC, in) })
			for _, g := range [][]byte{after[maxIn-len(in):], before[:len(in):len(in)]} {
				copy(g, in)
				var got []byte
				withDeflateAsm(true, func() { got = compressAt(t, asmC, g) })
				if !bytes.Equal(got, want) {
					t.Fatalf("level %d, %d bytes: assembly output differs", level, len(in))
				}
			}
			return want
		}
		for n := fsMinInput; n < 400; n++ {
			run(fsWords(uint64(n), n))
			run(jsonLike(uint64(n), n))
		}
		// (Level 1 has another loop above smallInputMax.)
		for _, size := range []int{400, smallInputMax + 100} {
			if size > smallInputMax && level != 1 {
				continue
			}
			// A match of l bytes that starts tail bytes before the end (near
			// the match before it, where the search skips no position).
			last := false
			for tail := fsInputMargin - 1; tail <= 24; tail++ {
				for l := 4; l <= tail; l++ {
					in := append(f2Words(uint64(tail), size), randData(uint64(100+l), 24+tail)...)
					none := matches(run(in))
					copy(in[len(in)-tail:], in[size:size+l])
					n := matches(run(in))
					last = last || tail == fsInputMargin && n > none
				}
			}
			if !last {
				t.Errorf("level %d, %d bytes: no match at the last position searched", level, size)
			}
		}
		for _, size := range []int{smallInputMax, maxIn} {
			// The end of the last block that filled the sequence store.
			words := f2Words(uint64(level), size)
			full := func(out []byte) (end int) {
				bs, err := walkBlocks(out)
				if err != nil {
					t.Fatal(err)
				}
				pos := 0
				for _, b := range bs {
					pos += b.ulen
					if b.nmatch == fastSeqStoreLength {
						end = pos
					}
				}
				return end
			}
			end := full(run(words))
			if end == 0 {
				t.Fatalf("level %d, %d bytes: the sequence store does not fill", level, size)
			}
			for d := 1; d <= 40 && end+d <= size; d++ {
				// (Closer to the end the last match may not be searched.)
				if got := full(run(words[:end+d])); got != end && d >= fsInputMargin {
					t.Fatalf("level %d, %d bytes: the sequence store fills at %d, want %d", level, end+d, got, end)
				}
			}
		}
	}
}

// FuzzDeflateSmallLoopAsmEquiv: the searches of the small-input tuning at
// levels 1 to 6 (fsLoopAsm, f2LoopAsm, f3LoopAsm, f4LoopAsm, f5LoopAsm,
// f6LoopAsm) give the Go loops' output and tables on the fuzz input, with
// reused compressors.
func FuzzDeflateSmallLoopAsmEquiv(f *testing.F) {
	f.Add([]byte("hello, hello, hello, world, hello, hello"))
	f.Add(jsonLike(1, 3000))
	f.Add(fsWords(2, 20000))
	f.Add(f2Words(3, 20000))
	f.Add(bytes.Repeat([]byte("abcdabcxabcd"), 50))
	f.Add(randData(4, 500))
	type pair struct{ goC, asmC *Compressor }
	var cs [6]pair
	for i := range cs {
		cs[i] = pair{mustCompressor(f, i+1), mustCompressor(f, i+1)}
		cs[i].goC.SetSmallInputTuning(true)
		cs[i].asmC.SetSmallInputTuning(true)
	}
	f.Fuzz(func(t *testing.T, in []byte) {
		for i, c := range cs {
			var want, got []byte
			withDeflateAsm(false, func() { want = compressAt(t, c.goC, in) })
			withDeflateAsm(true, func() { got = compressAt(t, c.asmC, in) })
			if !bytes.Equal(got, want) {
				t.Fatalf("level %d, %d bytes: assembly output differs", i+1, len(in))
			}
			same := c.goC.pg == nil || c.goC.pg.f2Base == c.asmC.pg.f2Base
			switch i {
			case 0:
				same = *c.goC.pf.fsTab == *c.asmC.pf.fsTab && c.goC.pf.fsBase == c.asmC.pf.fsBase
			case 1:
				same = same && *c.goC.pg.f2Tab == *c.asmC.pg.f2Tab
			case 2, 3:
				same = same && *c.goC.pg.f3Tab == *c.asmC.pg.f3Tab
			case 4, 5:
				same = same && *c.goC.pg.f5Short == *c.asmC.pg.f5Short && *c.goC.pg.f5Long == *c.asmC.pg.f5Long
			}
			if !same {
				t.Fatalf("level %d, %d bytes: tables differ", i+1, len(in))
			}
		}
	})
}
