//go:build !(amd64 || arm64) || appengine || noasm || purego || !gc

package deflate

// useMinCostPathAsm is false: no assembly minimum-cost path pass in this
// build.
const useMinCostPathAsm = false

// minCostPathAsm is never called (useMinCostPathAsm is false).
func minCostPathAsm(*nearOptimalState, *[deflateMaxMatchOffset + 1]uint8, int, int, int) int {
	return 0
}

// useMinCostPathAVX2 is false: minCostPathAVX2 is amd64 only.
const useMinCostPathAVX2 = false

// minCostPathAVX2 is never called (useMinCostPathAVX2 is false).
func minCostPathAVX2(*nearOptimalState, *[deflateMaxMatchOffset + 1]uint8, int, int, int) int {
	return 0
}
