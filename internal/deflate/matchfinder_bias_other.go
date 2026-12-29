//go:build !(amd64 || arm64) || appengine || noasm || purego || !gc

package deflate

// hcBiasAsm: no biased assembly loops in this build (matchfinder_bias.go).
const hcBiasAsm = false

// greedyLoopBiasAsm is never called (hcBiasAsm is false).
func greedyLoopBiasAsm(*greedyState, *deflateFreqs, *blockSplitStats, []byte, *greedyLoopState) {}

// greedyLoopBiasNoH3Asm is never called (hcBiasAsm is false).
func greedyLoopBiasNoH3Asm(*greedyState, *deflateFreqs, *blockSplitStats, []byte, *greedyLoopState) {}

// lazyLoopBiasAsm is never called (hcBiasAsm is false).
func lazyLoopBiasAsm(*greedyState, *deflateFreqs, *blockSplitStats, []byte, *lazyLoopState) {}

// lazyRowLoopBiasAsm is never called (hcBiasAsm is false).
func lazyRowLoopBiasAsm(*greedyState, *hcRowMatchfinder, *deflateFreqs, *blockSplitStats, []byte, *lazyLoopState) {
}
