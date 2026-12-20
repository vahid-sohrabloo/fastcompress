// Package fcgzhttp is HTTP middleware that compresses responses with this
// module's gzip and zstd encoders:
//
//	http.Handle("/", fcgzhttp.Handler(handler))
//
// or, with options:
//
//	wrap, err := fcgzhttp.New(fcgzhttp.ZstdLevel(3), fcgzhttp.MinSize(512))
//	if err != nil {
//		log.Fatal(err)
//	}
//	http.Handle("/", wrap(handler))
//
// It lives in its own module, versioned apart from the codecs.
//
// Transport is the client side: it asks for compressed responses and
// decodes them as they are read.
//
// # Negotiation
//
// The coding comes from the request's Accept-Encoding: the enabled coding
// (gzip or zstd) with the highest q-value, and zstd when both have the same
// q-value, unless PreferZstd(false). Tokens are case-insensitive; q=0
// rejects a coding; "x-gzip" counts as gzip when gzip is not listed. A "*"
// entry never selects a coding by itself, because clients that send only
// "*" often cannot decode the result; it does count as the q-value of
// identity when identity is not listed. When identity has a higher q-value
// than the chosen coding, the response is sent uncompressed. A request
// without Accept-Encoding gets an uncompressed response.
//
// Every response gets "Vary: Accept-Encoding" (once; a Vary that already
// lists Accept-Encoding or "*" is left alone), because the same URL can be
// sent compressed or not depending on that header. It is added again when
// the header is sent if the handler replaced Vary.
//
// # When a response is compressed
//
// The middleware holds back up to MinSize bytes (512 when it has to sniff
// the Content-Type and MinSize is smaller) before it decides. It does not
// compress when:
//
//   - the handler set Content-Encoding;
//   - the status has no body (1xx, 204, 304) or is 206, or the handler set
//     Content-Range: compressing part of a representation on the fly would
//     make the range meaningless;
//   - the body is shorter than MinSize (the Content-Length the handler set,
//     or the bytes written by the time the handler returns); such a body is
//     sent as written, with the handler's Content-Length;
//   - the Content-Type is not allowed (see ContentTypes and
//     ExceptContentTypes). When the handler set no Content-Type, it is
//     sniffed with http.DetectContentType from the held-back bytes and set,
//     as net/http would.
//
// A compressed response gets Content-Encoding, loses Content-Length (the
// compressed length is not known up front) and Accept-Ranges (byte ranges
// of the compressed body are not served), and a strong ETag becomes weak:
// "x" becomes W/"x". A strong ETag promises byte-identical content, which a
// compressed body is not; a weak one still lets If-None-Match (a weak
// comparison) answer 304 Not Modified. A handler that compares
// If-None-Match strongly will not match W/"x"; http.ServeContent compares
// weakly. A 304 stands for the 200 the client already holds, so its ETag
// is made weak only when the request's If-None-Match lists the weak form
// (W/"x") of the 304's strong ETag "x": that client holds the compressed
// 200, which carried W/"x". A client holding an uncompressed response sent
// "x" and gets "x" back, so the strong ETag that If-Range needs survives
// revalidation for images, video and short responses. A 304 to a request
// that accepts no coding is never weakened, even if that client holds a
// compressed response from an earlier request.
//
// If the handler set a Content-Length and the body it writes is shorter,
// the compressed stream is left unterminated and the handler panics with
// http.ErrAbortHandler, so net/http resets the connection, as it does for
// a short body without the middleware. Recovery middleware around this
// one should re-panic with http.ErrAbortHandler, or ignore it, as net/http
// intends. A Write past the Content-Length returns http.ErrContentLength
// and sends none of its bytes.
//
// As in net/http, the header is fixed at WriteHeader (explicit, or implied
// by the first Write): changes the handler makes later are ignored, except
// to trailers.
//
// A HEAD response is never compressed, but it gets the header fields a GET
// would get when the middleware can tell how the GET would be sent: when
// the handler sets a Content-Length (as http.ServeContent does) or writes
// the body, and the GET would be compressed, the HEAD response has the
// same Content-Encoding and no Content-Length (which would otherwise give
// the uncompressed length), and the body the handler writes is discarded.
// A HEAD handler that writes no body and sets no Content-Length gets no
// Content-Encoding.
//
// Flush commits the decision: a response that has not reached MinSize is
// compressed if the rest of the rules allow it (a handler that flushes is
// streaming, so its final size is unknown), and the compressor's pending
// output is flushed with it. Hijack works when the underlying
// ResponseWriter, or one it unwraps to, supports it; it sends what was
// written before handing over the connection. Unwrap returns the
// underlying ResponseWriter for http.ResponseController. WriteHeader with
// a 1xx status other than 101 (such as 103 Early Hints) is sent at once.
//
// The ResponseWriter handlers get always has the http.Flusher,
// http.Hijacker, http.Pusher and io.ReaderFrom methods; Flush, Hijack and
// Push return http.ErrNotSupported (Flush through FlushError) when nothing
// underneath supports them, and ReadFrom falls back to plain copying. An
// unsupported Hijack changes nothing. ReadFrom hands the body to the
// underlying writer's ReadFrom (sendfile in net/http) once the response is
// known to go out uncompressed.
//
// There is no padding against BREACH-style attacks: a response that mixes
// a secret with attacker-controlled input should not be compressed (set
// its Content-Type outside ContentTypes, or send it from an unwrapped
// handler), or the secret should be masked per response.
//
// # Levels and memory
//
// Gzip levels are package gzip's: HuffmanOnly (-2), DefaultCompression
// (-1, level 6), NoCompression (0), and 1 to 12. The default is level 6.
//
// Zstd levels are C's 1 to 19, and the default is 1. Levels 20 to 22 are
// left out: their window is larger than the 8 MiB that RFC 9659 allows for
// the zstd content coding, and browsers reject such frames (level 19's
// window is 8 MiB, level 20's 32 MiB). Memory per response grows with the
// level: compressing a 12 MB stream allocates about 1.5 MiB at zstd level
// 1, 15 MiB at level 9 and 90 MiB at level 19, and 3.7 MiB at gzip level 6.
// A server compressing many responses at once should stay at low levels,
// which is why the zstd default is 1. A ZstdWindow below the level's own
// window can lower the memory further; one above it raises it.
//
// Encoders are pooled per level and go back to the pool when the handler
// returns, also when it panics. The output is the same as a new gzip.Writer
// or zstd.Encoder at that level, which compresses on the calling goroutine
// (zstd.WithEncoderConcurrency(1)), except that the gzip encoder skips the
// match search on data that does not compress (GzipSkipIncompressibleMode,
// flate.SkipFast by default), which costs about 50 KiB more per gzip
// encoder (165 KiB with flate.SkipSafe).
//
// Version 0.2.0 replaced the v0.1 adapter for
// github.com/klauspost/compress/gzhttp (the Gzip and Zstd factories) with
// this middleware.
package fcgzhttp

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/vahid-sohrabloo/fastcompress/flate"
	"github.com/vahid-sohrabloo/fastcompress/gzip"
	"github.com/vahid-sohrabloo/fastcompress/zstd"
)

// The level ranges New accepts.
const (
	GzipMinLevel = gzip.HuffmanOnly // -2
	GzipMaxLevel = gzip.MaxLevel    // 12
	ZstdMinLevel = 1
	ZstdMaxLevel = 19 // the highest level whose window is at most 8 MiB
)

const (
	defaultMinSize = 1024
	sniffLen       = 512 // the bytes http.DetectContentType reads
	maxZstdWindow  = 8 << 20
)

// defaultExcept lists content types that are already compressed, so
// compressing them again only costs CPU.
var defaultExcept = []string{
	"video/*", "audio/*",
	"image/jpeg", "image/png", "image/gif", "image/webp", "image/avif",
	"image/heic", "image/heif", "image/jxl",
	"font/woff", "font/woff2",
	"application/zip", "application/x-zip-compressed", "application/gzip",
	"application/x-gzip", "application/zstd", "application/x-bzip2",
	"application/x-xz", "application/x-7z-compressed", "application/vnd.rar",
	"application/x-rar-compressed", "application/x-compress",
}

type config struct {
	gzipLevel  int
	zstdLevel  int
	zstdWindow int
	noGzip     bool
	noZstd     bool
	minSize    int
	types      []string // patterns as given; validated by New
	allow      bool     // types is an allow list, not an except list
	preferZstd bool
	gzipSkip   flate.SkipMode

	patterns []mediaPattern
	zstd     *zstdPools
}

// Option configures New.
type Option func(*config)

// GzipLevel sets the gzip level, GzipMinLevel to GzipMaxLevel. The default
// is gzip.DefaultCompression (level 6).
func GzipLevel(level int) Option { return func(c *config) { c.gzipLevel = level } }

// ZstdLevel sets C's zstd level, ZstdMinLevel to ZstdMaxLevel. The default
// is 1, the level with the least memory per response (see the package
// documentation); use DisableZstd to turn zstd off.
func ZstdLevel(level int) Option { return func(c *config) { c.zstdLevel = level } }

// ZstdWindow sets the zstd window to size bytes at every level, instead of
// C's window for the level. size must be a power of two from
// zstd.MinWindowSize (1 KiB) to 8 MiB, the most RFC 9659 allows. A smaller
// window finds fewer matches in large responses and saves memory mainly at
// low and middle levels, where the window is a large share of it: with 128
// KiB, a 12 MB stream allocates 1.1 MiB at level 1 (1.5 MiB with C's
// window), 1.8 MiB at level 3 (3.7) and 11 MiB at level 9 (15), but no less
// at level 19, whose search tables do not depend on the window. A window
// larger than the level's own (512 KiB at level 1, for example) raises the
// memory instead. The output is C's at that level with ZSTD_c_windowLog =
// log2(size).
func ZstdWindow(size int) Option { return func(c *config) { c.zstdWindow = size } }

// DisableGzip turns gzip off; clients that accept only gzip get
// uncompressed responses.
func DisableGzip() Option { return func(c *config) { c.noGzip = true } }

// DisableZstd turns zstd off; clients that accept only zstd get
// uncompressed responses.
func DisableZstd() Option { return func(c *config) { c.noZstd = true } }

// MinSize sets the smallest body, in bytes, that is compressed. The
// default is 1024: a smaller body fits in one packet either way. 0
// compresses every non-empty body.
func MinSize(n int) Option { return func(c *config) { c.minSize = n } }

// ContentTypes compresses only responses whose media type matches one of
// types, replacing the default and any earlier ContentTypes or
// ExceptContentTypes. A type is "type/subtype", "type/*" or "*/*", matched
// case-insensitively; parameters such as charset are ignored on both
// sides. A response with an empty Content-Type matches nothing.
func ContentTypes(types []string) Option {
	return func(c *config) { c.types, c.allow = types, true }
}

// ExceptContentTypes compresses every response except those whose media
// type matches one of types, replacing the default and any earlier
// ContentTypes or ExceptContentTypes. Matching is as in ContentTypes; an
// empty list compresses every type. The default excepts types that are
// already compressed: video/*, audio/*, image/jpeg, image/png, image/gif,
// image/webp, image/avif, image/heic, image/heif, image/jxl, font/woff,
// font/woff2, and the zip, gzip, zstd, bzip2, xz, 7z, rar and compress
// archive types.
func ExceptContentTypes(types []string) Option {
	return func(c *config) { c.types, c.allow = types, false }
}

// PreferZstd chooses zstd (true, the default) or gzip when a request
// accepts both with the same q-value.
func PreferZstd(prefer bool) Option { return func(c *config) { c.preferZstd = prefer } }

// GzipSkipIncompressibleMode selects the gzip encoder's incompressible-data
// shortcut (gzip.Writer.SetSkipIncompressibleMode): flate.SkipFast (the
// default), flate.SkipSafe or flate.SkipOff. With it on, parts of a body
// that do not compress (random bytes, or already-compressed data under a
// Content-Type that is not excepted) are sent as stored blocks without the
// match search. At level 6 SkipFast compresses random data about 20-55
// times faster than with the shortcut off, and 7-20 times faster than
// SkipSafe; on a body with nothing incompressible in it all three give the
// same output, at the same speed. SkipFast decides from a sample, so it can
// store data that only just compresses (already-compressed data such as
// JPEG: 0.5-2% larger than SkipSafe's output); SkipSafe reads all of it.
// Where it skips, the output can differ from libdeflate's in and around
// the skipped ranges; SkipOff gives libdeflate's exact bytes. It has no
// effect at NoCompression and HuffmanOnly.
func GzipSkipIncompressibleMode(m flate.SkipMode) Option {
	return func(c *config) { c.gzipSkip = m }
}

// GzipSkipIncompressible selects flate.SkipSafe (true; the default before
// v0.2.4) or flate.SkipOff (false): see GzipSkipIncompressibleMode.
func GzipSkipIncompressible(on bool) Option {
	return func(c *config) {
		c.gzipSkip = flate.SkipOff
		if on {
			c.gzipSkip = flate.SkipSafe
		}
	}
}

// New returns middleware that compresses responses as the package
// documentation describes. It returns an error for an invalid option: a
// level or window out of range, a negative MinSize, both codings disabled,
// an empty ContentTypes list or a malformed media type.
func New(opts ...Option) (func(http.Handler) http.Handler, error) {
	c := &config{
		gzipLevel:  gzip.DefaultCompression,
		zstdLevel:  ZstdMinLevel,
		minSize:    defaultMinSize,
		types:      defaultExcept,
		preferZstd: true,
		gzipSkip:   flate.SkipFast,
	}
	for _, o := range opts {
		o(c)
	}
	if c.noGzip && c.noZstd {
		return nil, errors.New("fcgzhttp: gzip and zstd are both disabled")
	}
	if c.gzipLevel < GzipMinLevel || c.gzipLevel > GzipMaxLevel {
		return nil, fmt.Errorf("fcgzhttp: gzip level %d is not from %d to %d", c.gzipLevel, GzipMinLevel, GzipMaxLevel)
	}
	if c.gzipSkip > flate.SkipFast {
		return nil, fmt.Errorf("fcgzhttp: gzip skip mode %d is not flate.SkipOff, SkipSafe or SkipFast", c.gzipSkip)
	}
	if c.zstdLevel < ZstdMinLevel || c.zstdLevel > ZstdMaxLevel {
		return nil, fmt.Errorf("fcgzhttp: zstd level %d is not from %d to %d", c.zstdLevel, ZstdMinLevel, ZstdMaxLevel)
	}
	c.zstd = &defaultZstd
	if c.zstdWindow != 0 {
		size := c.zstdWindow
		if size < zstd.MinWindowSize || size > maxZstdWindow || size&(size-1) != 0 {
			return nil, fmt.Errorf("fcgzhttp: zstd window %d is not a power of two from %d to %d", size, zstd.MinWindowSize, maxZstdWindow)
		}
		c.zstd = &zstdPools{window: size}
	}
	if c.minSize < 0 {
		return nil, fmt.Errorf("fcgzhttp: negative MinSize %d", c.minSize)
	}
	if c.allow && len(c.types) == 0 {
		return nil, errors.New("fcgzhttp: ContentTypes with no types")
	}
	for _, t := range c.types {
		p, err := parsePattern(t)
		if err != nil {
			return nil, err
		}
		c.patterns = append(c.patterns, p)
	}
	return c.wrap, nil
}

var defaultWrap = func() func(http.Handler) http.Handler {
	wrap, err := New()
	if err != nil {
		panic(err) // the defaults are valid
	}
	return wrap
}()

// Handler wraps h with the default settings: gzip level 6, zstd level 1,
// MinSize 1024, the default ExceptContentTypes, zstd preferred.
func Handler(h http.Handler) http.Handler { return defaultWrap(h) }

func (c *config) wrap(h http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		addVary(rw.Header())
		coding := c.negotiate(r.Header.Values("Accept-Encoding"))
		if coding == identity {
			v := &varyWriter{ResponseWriter: rw}
			h.ServeHTTP(v, r)
			if !v.sent {
				addVary(rw.Header()) // the handler may have replaced Vary
			}
			return
		}
		w := &responseWriter{
			rw: rw, cfg: c, coding: coding, head: r.Method == http.MethodHead,
			ifNoneMatch: r.Header.Values("If-None-Match"), declared: -1,
		}
		completed := false
		defer func() { w.finish(completed) }()
		h.ServeHTTP(w, r)
		completed = true
	})
}

// varyWriter is the writer for a response that is not compressed: it only
// puts Accept-Encoding back in Vary if the handler replaced Vary.
type varyWriter struct {
	http.ResponseWriter
	sent bool
}

func (v *varyWriter) send() {
	if !v.sent {
		v.sent = true
		addVary(v.Header())
	}
}

func (v *varyWriter) WriteHeader(code int) {
	if code >= 200 || code == http.StatusSwitchingProtocols {
		v.send()
	}
	v.ResponseWriter.WriteHeader(code)
}

func (v *varyWriter) Write(p []byte) (int, error) {
	v.send()
	return v.ResponseWriter.Write(p)
}

// ReadFrom keeps the underlying writer's ReadFrom (sendfile in net/http).
func (v *varyWriter) ReadFrom(r io.Reader) (int64, error) {
	v.send()
	if rf, ok := v.ResponseWriter.(io.ReaderFrom); ok {
		return rf.ReadFrom(r)
	}
	return io.Copy(struct{ io.Writer }{v.ResponseWriter}, r)
}

func (v *varyWriter) Flush() { _ = v.FlushError() }

func (v *varyWriter) FlushError() error {
	v.send()
	return http.NewResponseController(v.ResponseWriter).Flush()
}

func (v *varyWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(v.ResponseWriter).Hijack()
}

func (v *varyWriter) Push(target string, opts *http.PushOptions) error {
	return push(v.ResponseWriter, target, opts)
}

func (v *varyWriter) Unwrap() http.ResponseWriter { return v.ResponseWriter }

// push forwards an HTTP/2 server push to w, or to the first writer down
// its Unwrap chain that is an http.Pusher.
func push(w http.ResponseWriter, target string, opts *http.PushOptions) error {
	for {
		if p, ok := w.(http.Pusher); ok {
			return p.Push(target, opts)
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return http.ErrNotSupported
		}
		w = u.Unwrap()
	}
}

type coding int

const (
	identity coding = iota
	codingGzip
	codingZstd
)

// negotiate picks the coding for an Accept-Encoding field (its lines
// joined), as the package documentation describes.
func (c *config) negotiate(fields []string) coding {
	// q-values in thousandths; -1: not listed.
	gz, xgz, zs, id, star := -1, -1, -1, -1, -1
	for _, field := range fields {
		for entry := range strings.SplitSeq(field, ",") {
			name, params, _ := strings.Cut(entry, ";")
			name = strings.TrimSpace(name)
			q, ok := parseWeight(params)
			if !ok {
				continue
			}
			var slot *int
			switch {
			case strings.EqualFold(name, "gzip"):
				slot = &gz
			case strings.EqualFold(name, "x-gzip"):
				slot = &xgz
			case strings.EqualFold(name, "zstd"):
				slot = &zs
			case strings.EqualFold(name, "identity"):
				slot = &id
			case name == "*":
				slot = &star
			default:
				continue
			}
			if *slot < 0 { // the first entry for a coding counts
				*slot = q
			}
		}
	}
	if gz < 0 {
		gz = xgz
	}
	if id < 0 {
		id = star
	}
	if c.noGzip {
		gz = -1
	}
	if c.noZstd {
		zs = -1
	}
	best := max(gz, zs)
	if best <= 0 || id > best {
		return identity
	}
	if zs > gz || zs == gz && c.preferZstd {
		return codingZstd
	}
	return codingGzip
}

// parseWeight returns the q parameter in params (the text after a coding's
// first ";") in thousandths, 1000 when there is none. ok is false for a
// malformed q-value.
func parseWeight(params string) (q int, ok bool) {
	q = 1000
	for p := range strings.SplitSeq(params, ";") {
		k, v, found := strings.Cut(p, "=")
		if !found || !strings.EqualFold(strings.TrimSpace(k), "q") {
			continue
		}
		// qvalue = ( "0" [ "." 0*3DIGIT ] ) / ( "1" [ "." 0*3("0") ] )
		v = strings.TrimSpace(v)
		if v == "" || len(v) > 5 || v[0] != '0' && v[0] != '1' || len(v) > 1 && v[1] != '.' {
			return 0, false
		}
		q = int(v[0]-'0') * 1000
		scale := 100
		for i := 2; i < len(v); i++ {
			d := v[i] - '0'
			if d > 9 {
				return 0, false
			}
			q += int(d) * scale
			scale /= 10
		}
		if q > 1000 {
			return 0, false
		}
	}
	return q, true
}

// addVary adds Accept-Encoding to h's Vary unless Vary lists it or "*".
func addVary(h http.Header) {
	for _, v := range h.Values("Vary") {
		for field := range strings.SplitSeq(v, ",") {
			field = strings.TrimSpace(field)
			if field == "*" || strings.EqualFold(field, "Accept-Encoding") {
				return
			}
		}
	}
	h.Add("Vary", "Accept-Encoding")
}

// weakenETag makes a strong ETag in h weak.
func weakenETag(h http.Header) {
	if et := h.Get("Etag"); strings.HasPrefix(et, `"`) {
		h.Set("Etag", "W/"+et)
	}
}

type mediaPattern struct{ typ, sub string } // sub "*": any subtype

func parsePattern(s string) (mediaPattern, error) {
	t, sub, ok := strings.Cut(mediaType(s), "/")
	if !ok || t == "" || sub == "" || strings.ContainsAny(sub, "/ \t") || strings.ContainsAny(t, " \t") || t == "*" && sub != "*" {
		return mediaPattern{}, fmt.Errorf("fcgzhttp: content type pattern %q is not type/subtype, type/* or */*", s)
	}
	return mediaPattern{t, sub}, nil
}

// mediaType returns a Content-Type's media type, lowercased, without
// parameters.
func mediaType(ct string) string {
	ct, _, _ = strings.Cut(ct, ";")
	return strings.ToLower(strings.TrimSpace(ct))
}

func (c *config) allowType(ct string) bool {
	t, sub, ok := strings.Cut(mediaType(ct), "/")
	matched := false
	if ok {
		for _, p := range c.patterns {
			if p.typ == "*" || p.typ == t && (p.sub == "*" || p.sub == sub) {
				matched = true
				break
			}
		}
	}
	return matched == c.allow
}

func bodyAllowed(code int) bool {
	return code >= 200 && code != http.StatusNoContent && code != http.StatusNotModified
}

// contentLength returns the Content-Length in h, -1 when unset or invalid.
func contentLength(h http.Header) int64 {
	v := h.Get("Content-Length")
	if v == "" {
		return -1
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return -1
	}
	return n
}

type state int

const (
	stateBuffering state = iota // no decision yet
	statePlain
	stateCompress
	stateDone // the handler returned
)

var errDone = errors.New("fcgzhttp: response used after the handler returned")

// responseWriter holds back the start of a response until it can decide
// whether to compress it.
type responseWriter struct {
	rw     http.ResponseWriter
	cfg    *config
	coding coding
	head   bool

	code        int // the final status, once WriteHeader is called
	wroteHeader bool
	implicit    bool        // the status came from Write, not from the handler
	snap        http.Header // the header at an explicit WriteHeader, until sent
	state       state
	hijacked    bool
	buf         *[]byte // held-back body bytes, from bufPool
	enc         encoder
	declared    int64 // a compressed response's Content-Length, or -1
	written     int64 // body bytes a compressed response took in
	ifNoneMatch []string
}

var bufPool = sync.Pool{New: func() any { return new([]byte) }}

// Header returns the header map the handler sees. After an explicit
// WriteHeader, changes to it reach only trailers, as in net/http.
func (w *responseWriter) Header() http.Header { return w.rw.Header() }

// hdr returns the header the response is decided and sent with.
func (w *responseWriter) hdr() http.Header {
	if w.snap != nil {
		return w.snap
	}
	return w.rw.Header()
}

// restore makes the underlying header the snapshot taken at WriteHeader
// again, keeping the trailers the handler set since.
func (w *responseWriter) restore() {
	if w.snap == nil {
		return
	}
	h := w.rw.Header()
	trailer := func(k string) bool { return isTrailer(w.snap, k) }
	for k := range h {
		if _, ok := w.snap[k]; !ok && !trailer(k) {
			delete(h, k)
		}
	}
	for k, v := range w.snap {
		if !trailer(k) {
			h[k] = v
		}
	}
	w.snap = nil
}

// Unwrap returns the underlying ResponseWriter, for http.ResponseController.
func (w *responseWriter) Unwrap() http.ResponseWriter { return w.rw }

func (w *responseWriter) WriteHeader(code int) {
	if code < 100 || code > 999 {
		panic(fmt.Sprintf("invalid WriteHeader code %v", code)) // as net/http
	}
	if w.wroteHeader || w.state != stateBuffering {
		return // a second final status is ignored, as by net/http
	}
	if code < 200 && code != http.StatusSwitchingProtocols {
		w.rw.WriteHeader(code) // informational: sent now, not final
		return
	}
	w.wroteHeader = true
	w.code = code
	if d := w.decide(false, false); d != stateBuffering {
		w.commit(d)
	} else {
		// net/http sends the header as it is now; later changes are lost.
		w.snap = w.rw.Header().Clone()
	}
}

func (w *responseWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader && w.state == stateBuffering {
		// The implied WriteHeader(200), without its snapshot: the header is
		// cloned below only if this Write leaves the response held back.
		w.wroteHeader, w.code, w.implicit = true, http.StatusOK, true
		if d := w.decide(false, false); d != stateBuffering {
			w.commit(d)
		}
	}
	switch w.state {
	case statePlain:
		return w.rw.Write(p)
	case stateCompress:
		if w.declared >= 0 && w.written+int64(len(p)) > w.declared {
			return 0, http.ErrContentLength // as net/http: none of p is sent
		}
		w.written += int64(len(p))
		if w.enc == nil { // HEAD: the body is discarded
			return len(p), nil
		}
		return w.enc.Write(p)
	case stateDone:
		return 0, errDone
	}
	if w.buf == nil {
		w.buf = bufPool.Get().(*[]byte)
		*w.buf = (*w.buf)[:0]
	}
	if cl := contentLength(w.hdr()); cl >= 0 && int64(len(*w.buf)+len(p)) > cl {
		return 0, http.ErrContentLength // as net/http: none of p is sent
	}
	need := w.need()
	n := min(len(p), max(need-len(*w.buf), 0))
	*w.buf = append(*w.buf, p[:n]...)
	if len(*w.buf) < need {
		if w.snap == nil {
			// net/http fixes the header at the first Write; later changes
			// are lost.
			w.snap = w.rw.Header().Clone()
		}
		return len(p), nil
	}
	if err := w.commit(w.decide(true, false)); err != nil {
		return n, err
	}
	if n == len(p) {
		return len(p), nil
	}
	m, err := w.Write(p[n:])
	return n + m, err
}

// need returns how many bytes to hold back before deciding.
func (w *responseWriter) need() int {
	n := 0
	cl := contentLength(w.hdr())
	if cl < 0 {
		n = w.cfg.minSize
	}
	if _, ok := w.hdr()["Content-Type"]; !ok {
		n = max(n, sniffLen)
		if cl >= 0 {
			n = int(min(int64(n), cl))
		}
	}
	return max(n, 1)
}

// decide returns statePlain, stateCompress, or stateBuffering when the
// held-back bytes are not enough yet. final means no more bytes will come;
// streaming means the handler flushed, so the size is unknown but taken to
// be large enough.
func (w *responseWriter) decide(final, streaming bool) state {
	h := w.hdr()
	if !bodyAllowed(w.code) || w.code == http.StatusPartialContent || h.Get("Content-Range") != "" || h.Get("Content-Encoding") != "" {
		return statePlain
	}
	var held []byte
	if w.buf != nil {
		held = *w.buf
	}
	cl := contentLength(h)
	minSize := int64(max(w.cfg.minSize, 1))
	switch {
	case cl >= 0:
		if cl < minSize {
			return statePlain
		}
	case int64(len(held)) >= minSize || streaming:
	case final:
		return statePlain
	default:
		return stateBuffering
	}
	ct, set := "", false
	if v, ok := h["Content-Type"]; ok {
		set = true
		if len(v) > 0 {
			ct = v[0]
		}
	}
	if !set {
		if len(held) == 0 {
			if !final && !streaming && cl != 0 {
				return stateBuffering
			}
			return statePlain // nothing to sniff
		}
		if !final && !streaming && len(held) < sniffLen && int64(len(held)) != cl {
			return stateBuffering
		}
		// Set the type as net/http would, before the body is compressed.
		ct = http.DetectContentType(held)
		h.Set("Content-Type", ct)
	}
	if !w.cfg.allowType(ct) {
		return statePlain
	}
	return stateCompress
}

// commit sends the header for decision d and the held-back bytes.
func (w *responseWriter) commit(d state) error {
	w.restore()
	h := w.rw.Header()
	addVary(h) // the handler may have replaced Vary
	switch d {
	case stateCompress:
		if w.coding == codingZstd {
			h.Set("Content-Encoding", "zstd")
		} else {
			h.Set("Content-Encoding", "gzip")
		}
		w.declared = contentLength(h)
		h.Del("Content-Length")
		h.Del("Accept-Ranges")
		weakenETag(h)
		if !w.head {
			if w.coding == codingZstd {
				w.enc = w.cfg.zstd.get(w.rw, w.cfg.zstdLevel)
			} else {
				w.enc = newGzipWriter(w.rw, w.cfg.gzipLevel, w.cfg.gzipSkip)
			}
		}
	case statePlain:
		// A 304 stands for the 200 the client holds. If the client sent
		// back the weak form of this strong ETag, it holds the compressed
		// 200, which carried the weak form; so must the 304.
		if w.code == http.StatusNotModified && h.Get("Content-Encoding") == "" && w.heldWeak(h.Get("Etag")) {
			weakenETag(h)
		}
	}
	w.state = d
	// Trailer values the handler set already go out as trailers only.
	trailers := takeTrailers(h)
	if d == stateCompress || !w.implicit {
		w.rw.WriteHeader(w.code)
	} else if w.buf != nil && len(*w.buf) > 0 {
		// The first Write sends the 200, and the underlying writer sniffs
		// the Content-Type from it as it would without the middleware.
		held := *w.buf
		n, err := w.rw.Write(held)
		putTrailers(h, trailers)
		w.releaseBuf()
		if err == nil && n < len(held) {
			err = io.ErrShortWrite
		}
		return err
	}
	putTrailers(h, trailers)
	if w.buf == nil {
		return nil
	}
	defer w.releaseBuf()
	held := *w.buf
	if len(held) == 0 || d == stateCompress && w.enc == nil {
		return nil
	}
	var n int
	var err error
	if w.enc != nil {
		w.written += int64(len(held))
		n, err = w.enc.Write(held)
	} else {
		n, err = w.rw.Write(held)
	}
	if err == nil && n < len(held) {
		err = io.ErrShortWrite
	}
	return err
}

// heldWeak reports whether the request's If-None-Match lists W/ plus the
// strong ETag etag.
func (w *responseWriter) heldWeak(etag string) bool {
	if !strings.HasPrefix(etag, `"`) {
		return false
	}
	for _, v := range w.ifNoneMatch {
		// #entity-tag or "*"; an entity-tag is [W/] DQUOTE *etagc DQUOTE,
		// and etagc includes ",", so the list is not split on commas.
		for v != "" {
			v = strings.TrimLeft(v, " \t,")
			weak := strings.HasPrefix(v, "W/")
			rest := v
			if weak {
				rest = v[2:]
			}
			if end := strings.IndexByte(rest[min(1, len(rest)):], '"'); strings.HasPrefix(rest, `"`) && end >= 0 {
				tag := rest[:end+2]
				if weak && tag == etag {
					return true
				}
				v = rest[end+2:]
				continue
			}
			// "*" or a malformed entry: skip to the next comma.
			_, v, _ = strings.Cut(v, ",")
		}
	}
	return false
}

// isTrailer reports whether key k is a trailer in h: declared in Trailer,
// or named with http.TrailerPrefix.
func isTrailer(h http.Header, k string) bool {
	if strings.HasPrefix(k, http.TrailerPrefix) {
		return true
	}
	for _, v := range h["Trailer"] {
		for name := range strings.SplitSeq(v, ",") {
			if http.CanonicalHeaderKey(strings.TrimSpace(name)) == k {
				return true
			}
		}
	}
	return false
}

// takeTrailers removes the trailer values from h and returns them.
func takeTrailers(h http.Header) http.Header {
	var t http.Header
	for k, v := range h {
		if k != "Trailer" && isTrailer(h, k) {
			if t == nil {
				t = make(http.Header)
			}
			t[k] = v
		}
	}
	for k := range t {
		delete(h, k)
	}
	return t
}

func putTrailers(h, t http.Header) {
	for k, v := range t {
		h[k] = v
	}
}

// releaseBuf returns the held-back buffer to its pool.
func (w *responseWriter) releaseBuf() {
	if w.buf != nil {
		if cap(*w.buf) <= 64<<10 {
			bufPool.Put(w.buf)
		}
		w.buf = nil
	}
}

// Flush sends the header and everything written so far, deciding whether
// to compress if that is still open.
func (w *responseWriter) Flush() { _ = w.FlushError() }

// FlushError is Flush returning the error; http.ResponseController uses it.
func (w *responseWriter) FlushError() error {
	if w.state == stateDone {
		return errDone
	}
	if !w.wroteHeader && w.state == stateBuffering {
		w.WriteHeader(http.StatusOK)
	}
	if w.state == stateBuffering {
		if err := w.commit(w.decide(true, true)); err != nil {
			return err
		}
	}
	if w.enc != nil {
		if err := w.enc.Flush(); err != nil {
			return err
		}
	}
	return http.NewResponseController(w.rw).Flush()
}

// finish runs when the handler returns. completed is false when it
// panicked: then the compressed stream is left unterminated, so the client
// sees a truncated body rather than a complete-looking one.
func (w *responseWriter) finish(completed bool) {
	defer func() {
		w.releaseBuf()
		w.state = stateDone
	}()
	if !completed || w.hijacked {
		if w.enc != nil {
			w.enc.abort()
			w.enc = nil
		}
		return
	}
	if w.state == stateBuffering {
		if !w.wroteHeader {
			// Nothing written: net/http sends its empty 200.
			addVary(w.rw.Header()) // the handler may have replaced Vary
			return
		}
		if err := w.commit(w.decide(true, false)); err != nil {
			if w.enc != nil {
				w.enc.abort()
				w.enc = nil
			}
			return
		}
	}
	if w.enc != nil {
		if w.declared >= 0 && w.written < w.declared {
			// The body is shorter than its Content-Length. Leave the
			// stream unterminated and reset the connection, as net/http
			// does for a short body, so it does not look complete.
			w.enc.abort()
			w.enc = nil
			panic(http.ErrAbortHandler)
		}
		w.enc.Close() // the client is gone if this fails; nothing to report to
		w.enc = nil
	}
}

// Hijack sends what the handler wrote so far (uncompressed if no decision
// was made yet, or the compressor's pending output) and hands over the
// connection, if the underlying writer, or one it unwraps to, is an
// http.Hijacker; otherwise it returns http.ErrNotSupported and changes
// nothing. If that Hijacker then fails, what was written has been sent.
func (w *responseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if w.state == stateDone {
		return nil, nil, errDone
	}
	var hj http.Hijacker
	for x := w.rw; hj == nil; {
		if h, ok := x.(http.Hijacker); ok {
			hj = h
		} else if u, ok := x.(interface{ Unwrap() http.ResponseWriter }); ok {
			x = u.Unwrap()
		} else {
			return nil, nil, http.ErrNotSupported
		}
	}
	if w.state == stateBuffering && w.wroteHeader {
		if err := w.commit(statePlain); err != nil {
			return nil, nil, err
		}
	}
	if w.enc != nil {
		if err := w.enc.Flush(); err != nil {
			return nil, nil, err
		}
	}
	conn, brw, err := hj.Hijack()
	if err == nil {
		w.hijacked = true
	}
	return conn, brw, err
}

// Push forwards an HTTP/2 server push to the underlying writer, or returns
// http.ErrNotSupported.
func (w *responseWriter) Push(target string, opts *http.PushOptions) error {
	return push(w.rw, target, opts)
}

// ReadFrom copies r into the response. Once the response is known to go
// out uncompressed, it hands r to the underlying writer's ReadFrom, so
// net/http can use sendfile.
func (w *responseWriter) ReadFrom(r io.Reader) (n int64, err error) {
	if w.state == stateBuffering {
		// A pooled chunk no larger than what is held back, so a large
		// MinSize does not cost a large allocation per call.
		bp := bufPool.Get().(*[]byte)
		defer bufPool.Put(bp)
		size := min(w.need(), 32<<10)
		if cap(*bp) < size {
			*bp = make([]byte, size)
		}
		chunk := (*bp)[:size]
		for w.state == stateBuffering {
			m, rerr := r.Read(chunk)
			if m > 0 {
				wn, werr := w.Write(chunk[:m])
				n += int64(wn)
				if werr != nil {
					return n, werr
				}
			}
			if rerr == io.EOF {
				return n, nil
			}
			if rerr != nil {
				return n, rerr
			}
		}
	}
	if rf, ok := w.rw.(io.ReaderFrom); ok && w.state == statePlain {
		m, err := rf.ReadFrom(r)
		return n + m, err
	}
	m, err := io.Copy(struct{ io.Writer }{w}, r) // hides ReadFrom: no recursion
	return n + m, err
}

// encoder is a pooled gzip or zstd writer. Close ends the stream and
// returns the writer to its pool; abort returns it without ending the
// stream. After either, Write and Flush return errClosed.
type encoder interface {
	io.WriteCloser
	Flush() error
	abort()
}

var errClosed = errors.New("fcgzhttp: writer is closed")

var gzipPools [GzipMaxLevel - GzipMinLevel + 1]sync.Pool

type gzipWriter struct {
	w    *gzip.Writer
	pool *sync.Pool
}

// newGzipWriter returns a pooled gzip writer at level (in range), writing
// to w, with the incompressible-data shortcut set to skip. The pools are
// shared by every New, so the setting is made on each writer taken.
func newGzipWriter(w io.Writer, level int, skip flate.SkipMode) *gzipWriter {
	pool := &gzipPools[level-GzipMinLevel]
	gw, _ := pool.Get().(*gzip.Writer)
	if gw == nil {
		// NewWriterLevel fails only on a level outside the range.
		gw, _ = gzip.NewWriterLevel(w, level)
	} else {
		gw.Reset(w)
	}
	// The shortcut does nothing at these two levels; setting it there would
	// only allocate its tables.
	if level != gzip.NoCompression && level != gzip.HuffmanOnly && gw.SkipIncompressibleMode() != skip {
		gw.SetSkipIncompressibleMode(skip)
	}
	return &gzipWriter{w: gw, pool: pool}
}

func (g *gzipWriter) Write(p []byte) (int, error) {
	if g.w == nil {
		return 0, errClosed
	}
	return g.w.Write(p)
}

func (g *gzipWriter) Flush() error {
	if g.w == nil {
		return errClosed
	}
	return g.w.Flush()
}

func (g *gzipWriter) Close() error {
	if g.w == nil {
		return nil
	}
	err := g.w.Close()
	g.abort()
	return err
}

func (g *gzipWriter) abort() {
	if g.w == nil {
		return
	}
	g.w.Reset(nil)
	g.pool.Put(g.w)
	g.w = nil
}

// zstdPools holds one encoder pool per level for one window setting.
type zstdPools struct {
	window int // 0: C's window for the level
	pools  [ZstdMaxLevel - ZstdMinLevel + 1]sync.Pool
}

var defaultZstd zstdPools

type zstdWriter struct {
	e    *zstd.Encoder
	pool *sync.Pool
}

// get returns a pooled zstd writer at C's level (in range), writing to w.
func (f *zstdPools) get(w io.Writer, level int) *zstdWriter {
	pool := &f.pools[level-ZstdMinLevel]
	e, _ := pool.Get().(*zstd.Encoder)
	if e == nil {
		opts := []zstd.EOption{zstd.WithEncoderZstdLevel(level), zstd.WithEncoderConcurrency(1)}
		if f.window != 0 {
			opts = append(opts, zstd.WithWindowSize(f.window))
		}
		// NewWriter fails only on invalid options; these are valid.
		e, _ = zstd.NewWriter(w, opts...)
	} else {
		e.Reset(w)
	}
	return &zstdWriter{e: e, pool: pool}
}

func (z *zstdWriter) Write(p []byte) (int, error) {
	if z.e == nil {
		return 0, errClosed
	}
	return z.e.Write(p)
}

func (z *zstdWriter) Flush() error {
	if z.e == nil {
		return errClosed
	}
	return z.e.Flush()
}

func (z *zstdWriter) Close() error {
	if z.e == nil {
		return nil
	}
	err := z.e.Close()
	z.abort()
	return err
}

func (z *zstdWriter) abort() {
	if z.e == nil {
		return
	}
	z.e.Reset(nil)
	z.pool.Put(z.e)
	z.e = nil
}
