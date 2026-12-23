//go:build !amd64 || appengine || noasm || purego || !gc

package deflate

// useGenericAsm is false: there is no assembly generic loop in this build,
// so the call in decompressDefault is removed by the compiler.
const useGenericAsm = false

// decompressGenericAsm is never called (useGenericAsm is false); it decodes
// nothing and returns the state unchanged.
func decompressGenericAsm(_, _ []byte, _ *[litlenEnough]uint32, _ *[offsetEnough]uint32,
	_ uint32, bitbuf uint64, bitsleft uint32, inNext, outNext int) (uint64, uint32, int, int, int) {
	return bitbuf, bitsleft, inNext, outNext, fastloopContinue
}
