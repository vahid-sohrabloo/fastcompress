//go:build !amd64 || appengine || noasm || purego || !gc

package huf

// fillDTableX1 is fillDTableX1Go: the assembly is amd64 only.
func fillDTableX1(dt []uint16, huffWeight, symbols *[SymbolValueMax + 1]byte, rankVal *[TableLogMax + 1]uint32,
	rankStart *[16]uint32, nbSymbols, tableLog uint32) {
	fillDTableX1Go(dt, huffWeight, symbols, rankVal, rankStart, nbSymbols, tableLog)
}
