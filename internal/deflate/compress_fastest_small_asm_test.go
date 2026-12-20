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
