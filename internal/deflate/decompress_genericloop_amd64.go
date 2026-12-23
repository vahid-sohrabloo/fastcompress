//go:build amd64 && !appengine && !noasm && !purego && gc

package deflate

import "github.com/vahid-sohrabloo/fastcompress/internal/cpu"

// useGenericAsm selects the assembly generic loop of decompressDefault
// (decompress_genericloop_amd64.s), which needs BMI2 like the assembly fast
// loop. Without it the Go generic loop runs; the result is the same.
var useGenericAsm bool

func init() {
	cpu.RegisterAsm("deflate.decompressGenericBMI2", &useGenericAsm, fastloopAsmAvailable)
}

// decompressGenericAsm runs the iterations of the generic loop of
// decompressDefault (C: generic_loop) while an item starts with at least 8
// input bytes left, from the state at an item boundary. It returns the
// updated state and status: fastloopContinue at an item boundary with fewer
// than 8 input bytes left (the Go loop continues from there),
// fastloopEndOfBlock after the end-of-block codeword, fastloopBadData and
// fastloopInsufficientSpace where the Go loop returns libdeflateBadData and
// libdeflateInsufficientSpace (the state is then meaningless). tablebits is
// d.litlenTablebits.
//
//go:noescape
func decompressGenericAsm(in, out []byte, litlenTable *[litlenEnough]uint32, offsetTable *[offsetEnough]uint32,
	tablebits uint32, bitbuf uint64, bitsleft uint32, inNext, outNext int) (
	bitbufRet uint64, bitsleftRet uint32, inNextRet, outNextRet, status int)
