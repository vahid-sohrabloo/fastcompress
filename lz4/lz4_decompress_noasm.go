//go:build !(amd64 || arm64) || appengine || noasm || purego || !gc

package lz4

const useDecAsm = false

func decodeFastAsm(src, out []byte, ip, op, oend, lowPrefix int) (nip, nop, offset, ml, status int) {
	panic("lz4: no assembly decoder")
}

func decodeFastPrefix64kAsm(src, out []byte, ip, op, oend, lowPrefix int) (nip, nop, offset, ml, status int) {
	panic("lz4: no assembly decoder")
}

// decodeFastStart runs the fast loop of a block with less than 64 KB of
// history.
func decodeFastStart(src, out []byte, ip, op, oend, lowPrefix int) (nip, nop, offset, ml, status int) {
	return decodeFastAsm(src, out, ip, op, oend, lowPrefix)
}
