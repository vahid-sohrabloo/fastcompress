module github.com/vahid-sohrabloo/fastcompress/bench/fcgzhttp

go 1.25

require (
	github.com/klauspost/compress v1.20.5
	github.com/vahid-sohrabloo/fastcompress/fcgzhttp v0.2.0
)

require github.com/vahid-sohrabloo/fastcompress v0.2.7 // indirect

// Benchmarks the code in this repository. Kept in this nested module so
// that neither the root module nor fcgzhttp depends on klauspost/compress.
replace (
	github.com/vahid-sohrabloo/fastcompress => ../..
	github.com/vahid-sohrabloo/fastcompress/fcgzhttp => ../../fcgzhttp
)
