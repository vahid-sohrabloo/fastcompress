module github.com/vahid-sohrabloo/fastcompress/bench/smallinput

go 1.25

require (
	github.com/klauspost/compress v1.20.5
	github.com/vahid-sohrabloo/fastcompress v0.0.0
)

// Nested module so the root module never depends on klauspost/compress.
replace github.com/vahid-sohrabloo/fastcompress => ../..
