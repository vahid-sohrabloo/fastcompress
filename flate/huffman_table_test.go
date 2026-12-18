package flate_test

import (
	"fmt"
	"log"

	"github.com/vahid-sohrabloo/fastcompress/flate"
)

// Train a table once, from typical inputs, and use it in every Compressor.
func ExampleTrainHuffmanTable() {
	var samples [][]byte
	for i := range 50 {
		var b []byte
		for j := range 40 {
			b = fmt.Appendf(b, `{"id":%d,"name":"user-%d","active":%v},`, i*31+j, i^j, j%3 == 0)
		}
		samples = append(samples, b)
	}
	table, err := flate.TrainHuffmanTable(samples)
	if err != nil {
		log.Fatal(err)
	}
	saved, err := table.MarshalBinary() // to a file, for example
	if err != nil {
		log.Fatal(err)
	}

	loaded := new(flate.HuffmanTable)
	if err := loaded.UnmarshalBinary(saved); err != nil {
		log.Fatal(err)
	}
	c, err := flate.NewCompressor(flate.BestSpeed)
	if err != nil {
		log.Fatal(err)
	}
	c.SetHuffmanTable(loaded)
	out, err := c.AppendCompress(nil, samples[0])
	if err != nil {
		log.Fatal(err)
	}
	back, err := flate.NewDecompressor().AppendDecompress(nil, out, len(samples[0]))
	fmt.Println(len(saved), string(back) == string(samples[0]), err)
	// Output: 170 true <nil>
}
