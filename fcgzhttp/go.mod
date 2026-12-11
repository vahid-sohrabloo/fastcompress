module github.com/vahid-sohrabloo/fastcompress/fcgzhttp

go 1.25

require github.com/vahid-sohrabloo/fastcompress v0.2.10

// Builds and tests against the code in this repository. A module that
// requires fcgzhttp gets the fastcompress version required above, or a
// later one.
replace github.com/vahid-sohrabloo/fastcompress => ../
