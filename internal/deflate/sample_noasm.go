//go:build !amd64 || appengine || noasm || purego || !gc

package deflate

// useSampleAsm is false: there is no assembly sample loop in this build.
const useSampleAsm = false

// samplePairsAsm is never called (useSampleAsm is false).
func samplePairsAsm(p *byte, part, piece int, maxPairs uint32) bool { panic("unreachable") }
