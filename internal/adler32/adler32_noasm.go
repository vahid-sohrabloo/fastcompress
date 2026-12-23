//go:build !amd64 || appengine || noasm || purego || !gc

package adler32

// updateVec: no vector loop, Update does all of p in Go.
func updateVec(adler uint32, p []byte) (uint32, []byte) { return adler, p }
