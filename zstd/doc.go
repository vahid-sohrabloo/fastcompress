// Package zstd is a Go port of zstd v1.5.7 (libzstd, by Meta Platforms;
// BSD 3-Clause), without cgo: the compressor, whose output is C's byte for
// byte at the same level and parameters, and the decompressor. The API
// follows github.com/klauspost/compress/zstd (Encoder, Decoder, EncodeAll,
// DecodeAll and their options).
//
// On amd64 and arm64, unless built with the noasm or purego tag, assembly
// replaces the Go code of the hot loops. It produces the same output as the
// Go code.
package zstd
