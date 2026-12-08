package fcgzhttp_test

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/vahid-sohrabloo/fastcompress/fcgzhttp"
	"github.com/vahid-sohrabloo/fastcompress/zstd"
)

func Example() {
	wrap, err := fcgzhttp.New(fcgzhttp.ZstdLevel(3))
	if err != nil {
		log.Fatal(err)
	}
	handler := wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, strings.Repeat("hello, world\n", 200))
	}))

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "gzip, zstd")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	d, err := zstd.NewReader(nil)
	if err != nil {
		log.Fatal(err)
	}
	defer d.Close()
	body, err := d.DecodeAll(rec.Body.Bytes(), nil)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(rec.Header().Get("Content-Encoding"), rec.Header().Get("Vary"))
	fmt.Println(rec.Body.Len() < len(body), len(body))
	// Output:
	// zstd Accept-Encoding
	// true 2600
}
