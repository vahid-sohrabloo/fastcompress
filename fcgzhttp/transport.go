package fcgzhttp

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/vahid-sohrabloo/fastcompress/gzip"
	"github.com/vahid-sohrabloo/fastcompress/zstd"
)

// TransportOption configures Transport.
type TransportOption func(*transport)

// TransportEnableGzip asks for gzip and decodes gzip responses (true, the
// default) or leaves gzip out (false).
func TransportEnableGzip(on bool) TransportOption { return func(t *transport) { t.gzip = on } }

// TransportEnableZstd asks for zstd and decodes zstd responses (true, the
// default) or leaves zstd out (false).
func TransportEnableZstd(on bool) TransportOption { return func(t *transport) { t.zstd = on } }

// TransportAlwaysDecompress decodes gzip and zstd responses also when the
// transport did not ask for them (the caller set Accept-Encoding, or the
// request is HEAD or Range), and also a coding that is disabled. The
// default is false: those responses are returned as they were sent.
func TransportAlwaysDecompress(on bool) TransportOption {
	return func(t *transport) { t.always = on }
}

// TransportCustomEval decides from each response's header whether it is
// decoded: when fn returns false the response is returned as it was sent;
// when it returns true, a gzip or zstd body is decoded, whether or not the
// transport asked for that coding.
func TransportCustomEval(fn func(header http.Header) bool) TransportOption {
	return func(t *transport) { t.eval = fn }
}

// Transport wraps parent (http.DefaultTransport when nil) so that requests
// ask for compressed responses and the responses are decoded on the fly,
// with pooled decoders:
//
//	client := &http.Client{Transport: fcgzhttp.Transport(nil,
//		fcgzhttp.TransportEnableZstd(false))}
//
// It is a replacement for github.com/klauspost/compress/gzhttp.Transport,
// with the same options (named the same), defaults and rules.
//
// A request that has no Accept-Encoding, no Range and is not HEAD is sent
// with "Accept-Encoding: zstd,gzip" (only the enabled codings); the
// caller's request is not modified. When the response's Content-Encoding is
// one of the codings asked for, the body is decoded as it is read, and the
// response loses Content-Encoding and Content-Length, gets ContentLength -1
// and has Uncompressed set, as when net/http decodes gzip itself. Every
// other response, and every response to a request that set Accept-Encoding
// itself, is returned as the parent sent it (unless TransportAlwaysDecompress
// or TransportCustomEval say otherwise), as is a response with more than one
// Content-Encoding or a writable Body (101 Switching Protocols). HEAD requests (nginx sends a wrong Content-Length for
// them, golang.org/issue/5522) and Range requests (part of a compressed
// stream cannot be decoded, golang.org/issue/8923) are sent unchanged.
//
// The body's Close can run during a Read, as net/http allows; the decoder
// goes back to its pool when the body is read to its end or fails, or is
// closed, whichever comes first. A zstd frame may use a window of up to
// 32 MiB, as with gzhttp (RFC 9659 limits the zstd content coding to 8 MiB,
// so conforming servers stay well under it).
func Transport(parent http.RoundTripper, opts ...TransportOption) http.RoundTripper {
	t := &transport{parent: parent, gzip: true, zstd: true}
	for _, o := range opts {
		o(t)
	}
	if t.parent == nil {
		t.parent = http.DefaultTransport
	}
	switch {
	case t.zstd && t.gzip:
		t.acceptEncoding = "zstd,gzip"
	case t.zstd:
		t.acceptEncoding = "zstd"
	case t.gzip:
		t.acceptEncoding = "gzip"
	}
	return t
}

type transport struct {
	parent         http.RoundTripper
	gzip, zstd     bool
	always         bool
	eval           func(http.Header) bool
	acceptEncoding string // "" when both are disabled
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	out := req
	if t.acceptEncoding != "" && req.Method != http.MethodHead &&
		req.Header.Get("Accept-Encoding") == "" && req.Header.Get("Range") == "" {
		// A RoundTripper must not modify the request: send a copy with
		// its own header map (the body and everything else are shared, as
		// in req.Clone, which would also copy the URL, trailers and
		// forms). The value slices are capped, so an append to one of them
		// further down cannot write into the caller's array.
		out = new(http.Request)
		*out = *req
		out.Header = make(http.Header, len(req.Header)+1)
		for k, v := range req.Header {
			out.Header[k] = v[:len(v):len(v)]
		}
		out.Header["Accept-Encoding"] = []string{t.acceptEncoding}
	}
	requested := out != req

	resp, err := t.parent.RoundTrip(out)
	if err != nil {
		return resp, err
	}
	if requested && resp.Request == out {
		// As when net/http asks for gzip itself, the response refers to
		// the caller's request.
		resp.Request = req
	}
	if _, ok := resp.Body.(io.Writer); ok {
		// A writable body (a 101 Switching Protocols connection) carries
		// another protocol: wrapping it would hide its Write and decode its
		// traffic. gzhttp leaves it alone too.
		return resp, nil
	}
	// gzhttp's rules: a custom evaluation decides alone; otherwise a
	// response is looked at only when the transport asked for a coding,
	// or always.
	decodeAny := t.always
	if t.eval != nil {
		if !t.eval(resp.Header) {
			return resp, nil
		}
		decodeAny = true
	} else if !requested && !t.always {
		return resp, nil
	}
	ces := resp.Header.Values("Content-Encoding")
	if len(ces) != 1 {
		return resp, nil // none, or stacked codings this cannot undo
	}
	var zstdBody bool
	switch ce := strings.TrimSpace(ces[0]); {
	case (decodeAny || t.gzip) && asciiEqualFold(ce, "gzip"):
	case (decodeAny || t.zstd) && asciiEqualFold(ce, "zstd"):
		zstdBody = true
	default:
		return resp, nil // also "gzip, br" and other lists
	}
	resp.Body = &decodedBody{body: resp.Body, zstd: zstdBody}
	resp.Header.Del("Content-Encoding")
	resp.Header.Del("Content-Length")
	resp.ContentLength = -1
	resp.Uncompressed = true
	return resp, nil
}

var (
	gzipReaders sync.Pool // *gzip.Reader
	zstdReaders sync.Pool // *zstd.Decoder
)

// eofReader is what a pooled gzip.Reader is reset to, so that it does not
// keep the last response body alive. It has no state, so concurrent
// releases can share it.
type eofReader struct{}

func (eofReader) Read([]byte) (int, error) { return 0, io.EOF }

// asciiEqualFold is strings.EqualFold for ASCII only, so "zſtd" (with
// U+017F) is not "zstd".
func asciiEqualFold(s, t string) bool {
	if len(s) != len(t) {
		return false
	}
	for i := range len(s) {
		a, b := s[i], t[i]
		if 'A' <= a && a <= 'Z' {
			a += 'a' - 'A'
		}
		if 'A' <= b && b <= 'Z' {
			b += 'a' - 'A'
		}
		if a != b {
			return false
		}
	}
	return true
}

// decodedBody states.
const (
	bodyReading = 1 << iota // a Read is in progress
	bodyClosed
)

// decodedBody is a response body decoded as it is read. The decoder is
// taken from its pool at the first Read. state lets Close run during a
// Read: the decoder is then released by whichever of the two ends last.
type decodedBody struct {
	body  io.ReadCloser
	zstd  bool
	state atomic.Uint32
	gz    *gzip.Reader
	zd    *zstd.Decoder
	dec   io.Reader // gz or zd, once started
	err   error     // sticky
}

func (b *decodedBody) Read(p []byte) (int, error) {
	if !b.state.CompareAndSwap(0, bodyReading) {
		return 0, http.ErrBodyReadAfterClose
	}
	n, err := b.read(p)
	if err != nil {
		b.release() // this Read still owns the decoder
	}
	if b.state.And(^uint32(bodyReading))&bodyClosed != 0 {
		b.release() // Close ran during this Read and left it to us
	}
	return n, err
}

func (b *decodedBody) read(p []byte) (int, error) {
	if b.err != nil {
		return 0, b.err
	}
	if b.dec == nil {
		if err := b.start(); err != nil {
			b.err = err
			return 0, err
		}
	}
	n, err := b.dec.Read(p)
	if err != nil {
		b.err = err
	}
	return n, err
}

// start takes a decoder from its pool and points it at the body. A gzip
// Reader reads the member header here; an empty body gives io.EOF.
func (b *decodedBody) start() error {
	if b.zstd {
		zd, _ := zstdReaders.Get().(*zstd.Decoder)
		if zd == nil {
			var err error
			zd, err = zstd.NewReader(nil, zstd.WithDecoderConcurrency(1),
				zstd.WithDecoderMaxWindow(32<<20), zstd.WithDecoderLowmem(true))
			if err != nil {
				return err
			}
		}
		b.zd, b.dec = zd, zd
		return zd.Reset(b.body)
	}
	gz, _ := gzipReaders.Get().(*gzip.Reader)
	if gz == nil {
		gz = new(gzip.Reader) // Reset makes it NewReader's, and keeps it on an error
	}
	b.gz, b.dec = gz, gz
	return gz.Reset(b.body)
}

// release puts the decoder back in its pool, without its reference to the
// body. Only the owner of the decoder calls it (see decodedBody).
func (b *decodedBody) release() {
	if b.gz != nil {
		_ = b.gz.Reset(eofReader{})
		gzipReaders.Put(b.gz)
		b.gz = nil
	}
	if b.zd != nil {
		_ = b.zd.Reset(nil)
		// A stream left inside a frame (closed early, or broken) keeps
		// that frame's window buffers, up to 32 MiB, until the next
		// Reset; such a decoder is left to the garbage collector.
		if b.err == io.EOF {
			zstdReaders.Put(b.zd)
		}
		b.zd = nil
	}
	b.dec = nil
	if b.err == nil {
		b.err = http.ErrBodyReadAfterClose
	}
}

func (b *decodedBody) Close() error {
	if b.state.Or(bodyClosed) == 0 {
		b.release()
	}
	return b.body.Close()
}
