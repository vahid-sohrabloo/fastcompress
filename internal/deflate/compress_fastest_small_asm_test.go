package deflate

import (
	"bytes"
	"testing"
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
