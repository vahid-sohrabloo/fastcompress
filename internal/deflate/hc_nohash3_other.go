//go:build !(amd64 || arm64) || appengine || noasm || purego || !gc

package deflate

// hcNoH3Asm: no assembly loops without hash3 in this build (hc_nohash3.go).
const hcNoH3Asm = false

// greedyLoopNoH3Asm is never called (hcNoH3Asm is false).
func greedyLoopNoH3Asm(*greedyState, *deflateFreqs, *blockSplitStats, []byte, *greedyLoopState) {}
