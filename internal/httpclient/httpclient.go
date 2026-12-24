// Translated from httpx 0.23.0 (no file of app/). See ADR 0028.

// Package httpclient ports the behavior of httpx that the port keeps (rulebook §2, "HTTP",
// "The client"). Client.Do sets the User-Agent of the server, as each request of the
// original does. A caller of Client.Do sets the other headers. Like httpx, the client adds
// `Accept: */*` to a request that has no Accept header.
package httpclient

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html/charset"
	"golang.org/x/net/http/httpproxy"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/encoding/unicode/utf32"

	"github.com/nevkontakte/microblog.go/internal/config"
)

// maxRedirects is httpx's DEFAULT_MAX_REDIRECTS.
const maxRedirects = 20

// retriesBackoffFactor is httpcore's RETRIES_BACKOFF_FACTOR.
const retriesBackoffFactor = 500 * time.Millisecond

// Client is the port of httpx.AsyncClient. Its Do reads the whole response, as httpx does
// for a request that is not streamed.
type Client struct {
	client *http.Client
}

// NewClient makes the port of httpx.AsyncClient(timeout=httpx.Timeout(timeout),
// transport=httpx.AsyncHTTPTransport(retries=retries), follow_redirects=followRedirects).
// The default of httpx is a timeout of 5 s, no retries and no redirects. httpx reads the
// proxy variables only for a client that gets no transport argument: useEnvProxy is true for
// such a client, and false for the media proxy, which passes a transport. The client reads
// the variables when NewClient makes it, as httpx does. httpx also reads ALL_PROXY, and
// httpproxy.FromEnvironment does not. No test of the port sets it (ADR 0038).
//
// TODO(port): take an options struct after parity, so that a call names each value in place
// of two booleans in a row.
func NewClient(timeout time.Duration, retries int, followRedirects bool, useEnvProxy bool) *Client {
	dialer := &net.Dialer{Timeout: timeout}
	// httpx uses HTTP/1.1 only. A custom DialContext and no ForceAttemptHTTP2 give the same.
	// The default Accept-Encoding and its decoding stay (ADR 0027).
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := dialWithRetries(ctx, dialer, retries, network, addr)
			if err != nil {
				return nil, err
			}
			return &writeTimeoutConn{Conn: conn, timeout: timeout}, nil
		},
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
	}
	if useEnvProxy {
		// httpx reads the proxy variables when it makes the client. http.ProxyFromEnvironment
		// reads them only once in a process.
		proxy := httpproxy.FromEnvironment().ProxyFunc()
		transport.Proxy = func(r *http.Request) (*url.URL, error) { return proxy(r.URL) }
	}
	// An httpx client keeps the cookies of its responses, redirects included. cookiejar.New
	// fails only for bad options, and it gets none.
	jar, _ := cookiejar.New(nil)
	// Never set http.Client.Timeout: it limits the whole exchange, including the body.
	return &Client{client: &http.Client{
		Transport: &readTimeoutTransport{base: transport, timeout: timeout},
		Jar:       jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if !followRedirects {
				return http.ErrUseLastResponse
			}
			if len(via) > maxRedirects {
				return errors.New("too many redirects")
			}
			// net/http adds a Referer to a redirect, httpx never does. A Referer of the
			// caller stays.
			if via[0].Header.Get("Referer") == "" {
				req.Header.Del("Referer")
			}
			return nil
		},
	}}
}

// Do sends req with the User-Agent of the server, and reads the whole body of the
// response. It replaces a User-Agent that req has. An error while it reads the body is a
// transport error (*url.Error), because httpx's ReadTimeout and ReadError are
// httpx.HTTPError. Do does not check the status: see Response.IsSuccess.
func (c *Client) Do(req *http.Request) (*Response, error) {
	// Each request of the original sends config.USER_AGENT, also the media proxy, which
	// replaces the User-Agent of its client.
	req.Header.Set("User-Agent", config.UserAgent)
	httpResp, err := c.client.Do(req)
	if err != nil {
		// http.Client.Do returns a *url.Error that names the method and the URL.
		return nil, err
	}
	return newResponse(httpResp)
}

// Get is `client.get(rawURL, params=params, headers={"User-Agent": config.USER_AGENT})`.
// It sends a GET request. Each parameter of params
// replaces the parameter of rawURL with the same name, as in httpx. A nil params keeps the
// query of rawURL as it is. Get does not check the status: see Response.IsSuccess. It
// returns an error when rawURL does not parse, and the errors of Do.
func (c *Client) Get(ctx context.Context, rawURL string, params url.Values) (*Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("make the GET request for %s: %w", rawURL, err)
	}
	if len(params) > 0 {
		query := req.URL.Query()
		for key, values := range params {
			query[key] = values
		}
		req.URL.RawQuery = query.Encode()
	}
	return c.Do(req)
}

// CloseIdleConnections closes the connections that no request uses. The original closes
// its client at the end of `async with`.
func (c *Client) CloseIdleConnections() {
	c.client.CloseIdleConnections()
}

// writeTimeoutConn ports httpx's write timeout: each write of the request must end within
// the timeout. ResponseHeaderTimeout starts only after the whole request is written.
type writeTimeoutConn struct {
	net.Conn
	timeout time.Duration
}

func (c *writeTimeoutConn) Write(p []byte) (int, error) {
	if err := c.Conn.SetWriteDeadline(time.Now().Add(c.timeout)); err != nil {
		return 0, fmt.Errorf("set the write deadline: %w", err)
	}
	return c.Conn.Write(p)
}

// dialWithRetries ports httpcore's retry loop: it tries a failed connection again
// `retries` times. The delays are 0, 0.5 s, 1 s, 2 s, and so on.
func dialWithRetries(ctx context.Context, dialer *net.Dialer, retries int, network, addr string) (net.Conn, error) {
	var delay time.Duration
	for left := retries; ; left-- {
		conn, err := dialer.DialContext(ctx, network, addr)
		if err == nil {
			return conn, nil
		}
		if left <= 0 || ctx.Err() != nil {
			return nil, err
		}
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if delay == 0 {
			delay = retriesBackoffFactor
		} else {
			delay *= 2
		}
	}
}

// timeoutError is the error of a read that took longer than the timeout. As in httpx's
// ReadTimeout, Timeout() is true.
type timeoutError struct{}

func (timeoutError) Error() string   { return "read timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

// readTimeoutTransport wraps the body of each response in a readTimeoutBody. It also adds
// Accept: */* to a request that has no Accept header, as httpx does.
type readTimeoutTransport struct {
	base    http.RoundTripper
	timeout time.Duration
}

func (t *readTimeoutTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("Accept") == "" {
		req = req.Clone(req.Context())
		req.Header.Set("Accept", "*/*")
	}
	ctx, cancel := context.WithCancel(req.Context())
	resp, err := t.base.RoundTrip(req.WithContext(ctx))
	if err != nil {
		cancel()
		return nil, err
	}
	resp.Body = &readTimeoutBody{
		body:    resp.Body,
		req:     req,
		cancel:  cancel,
		timeout: t.timeout,
	}
	return resp, nil
}

// CloseIdleConnections is called by http.Client.CloseIdleConnections. The original closes
// its client at the end of `async with`.
func (t *readTimeoutTransport) CloseIdleConnections() {
	if closer, ok := t.base.(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
}

// readTimeoutBody limits each Read of a body to a timeout. A timer starts again at each
// Read. When it expires, it cancels the request.
type readTimeoutBody struct {
	body     io.ReadCloser
	req      *http.Request
	cancel   context.CancelFunc
	timeout  time.Duration
	timedOut atomic.Bool
}

func (b *readTimeoutBody) Read(p []byte) (int, error) {
	timer := time.AfterFunc(b.timeout, func() {
		b.timedOut.Store(true)
		b.cancel()
	})
	n, err := b.body.Read(p)
	timer.Stop()
	if err == nil {
		return n, nil
	}
	b.cancel()
	if errors.Is(err, io.EOF) {
		return n, err
	}
	if b.timedOut.Load() {
		err = timeoutError{}
	} else if b.req.Context().Err() != nil {
		// The caller cancelled the request: the context error goes back unchanged.
		return n, b.req.Context().Err()
	}
	// Like httpx, report a failed read as a transport error.
	return n, &url.Error{Op: b.req.Method, URL: b.req.URL.String(), Err: err}
}

func (b *readTimeoutBody) Close() error {
	b.cancel()
	return b.body.Close()
}

// Response is the port of the parts of httpx.Response that the callers use. Client.Do reads
// the body once, so the message of an error can use it after the HTTP body is closed.
type Response struct {
	// URL is the URL of the last request, after the redirects.
	URL        string
	StatusCode int
	// Reason is the reason phrase of the status line.
	Reason string
	Header http.Header
	// Body is the content, after the decoding of the transport.
	Body []byte
}

// newResponse reads the whole body of resp, then closes it.
func newResponse(resp *http.Response) (*Response, error) {
	// The body is read to its end, so an error of Close changes nothing.
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		// A failed read of the body is already a *url.Error or the context error
		// (readTimeoutBody.Read), so the error goes back as it is.
		return nil, err
	}
	reason := strings.TrimSpace(strings.TrimPrefix(resp.Status, strconv.Itoa(resp.StatusCode)))
	if reason == "" {
		reason = http.StatusText(resp.StatusCode)
	}
	return &Response{
		URL:        resp.Request.URL.String(),
		StatusCode: resp.StatusCode,
		Reason:     reason,
		Header:     resp.Header,
		Body:       body,
	}, nil
}

// charsetEncoding is `Response.charset_encoding`: the charset parameter of the
// Content-Type header, or "" when it has none.
func (r *Response) charsetEncoding() string {
	contentType := r.Header.Get("Content-Type")
	if contentType == "" {
		return ""
	}
	// cgi.parse_header reads some malformed values that mime.ParseMediaType refuses. Then the
	// port uses no charset (ADR 0038).
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return ""
	}
	return strings.Trim(params["charset"], `'"`)
}

// Text is `Response.text`. It decodes the body with the charset of the Content-Type header,
// or as UTF-8 when the charset is missing or unknown. It replaces the bytes that it cannot
// decode.
func (r *Response) Text() string {
	if len(r.Body) == 0 {
		return ""
	}
	// charset.Lookup gives the labels their WHATWG meaning, not Python's: "latin-1" is
	// unknown, and "iso-8859-1" and "ascii" are windows-1252 (ADR 0038).
	enc, _ := charset.Lookup(r.charsetEncoding())
	if enc == nil {
		enc = unicode.UTF8
	}
	return decode(enc, r.Body)
}

// JSON is `Response.json`. It decodes the body into v, as json.Unmarshal does. Without a
// charset in the header, it guesses the Unicode encoding of the body from its first bytes.
func (r *Response) JSON(v any) error {
	if r.charsetEncoding() == "" && len(r.Body) > 3 {
		if enc, skipBOM := guessJSONUTF(r.Body); enc != nil {
			// httpx decodes strictly here, so a bad byte is an error.
			body, err := strictDecode(enc, r.Body)
			if err != nil {
				return fmt.Errorf("decode the JSON body of %s: %w", r.URL, err)
			}
			if skipBOM {
				body = bytes.TrimPrefix(body, []byte{0xEF, 0xBB, 0xBF})
			}
			if err := json.Unmarshal(body, v); err != nil {
				return fmt.Errorf("parse the JSON body of %s: %w", r.URL, err)
			}
			return nil
		}
	}
	if err := json.Unmarshal([]byte(r.Text()), v); err != nil {
		return fmt.Errorf("parse the JSON text of %s: %w", r.URL, err)
	}
	return nil
}

// IsSuccess is `Response.is_success`: true when the status is 2xx.
func (r *Response) IsSuccess() bool {
	return r.StatusCode >= 200 && r.StatusCode <= 299
}

// RaiseForStatus is `Response.raise_for_status`. It returns a ClientError when the status is
// not 2xx.
//
// TODO(port): rename to ErrorForStatus after parity. Go does not raise.
func (r *Response) RaiseForStatus() error {
	if !r.IsSuccess() {
		return &ClientError{Response: r}
	}
	return nil
}

// linkSeparator splits the Link header between links, as parse_header_links does.
var linkSeparator = regexp.MustCompile(`, *<`)

// Link is one link of the Link header, as httpx's parse_header_links gives it.
type Link struct {
	// Key is the key of the link in the dict of `Response.links`: its rel, or its URL when
	// the rel is missing or empty.
	Key string
	// URL is the target of the link, without the angle brackets. A parameter named "url"
	// replaces it, as in httpx.
	URL string
	// Params maps the name of each parameter, such as "rel", to its value without quotes.
	Params map[string]string
}

// Links is `Response.links`. It parses the Link header into links, in the order of the
// Python dict: a repeated key keeps the place of its first link and takes its last link.
// It returns nil when the response has no Link header.
func (r *Response) Links() []Link {
	// httpx parses the repeated headers joined with ", ", as RFC 9110 lets a recipient do.
	// Parsing each header alone differs on bad input: an empty header adds a link with an
	// empty key here.
	//
	// TODO(port): after parity, parse the header as RFC 8288 says, one header at a time.
	// httpx also splits a link at ", <" in a quoted value.
	header := strings.Trim(strings.Join(r.Header.Values("Link"), ", "), ` '"`)
	if header == "" {
		return nil
	}
	var links []Link
	index := map[string]int{}
	for _, val := range linkSeparator.Split(header, -1) {
		target, params, _ := strings.Cut(val, ";")
		link := Link{URL: strings.Trim(target, `<> '"`), Params: map[string]string{}}
		for _, param := range strings.Split(params, ";") {
			kv := strings.Split(param, "=")
			if len(kv) != 2 {
				break
			}
			link.Params[strings.Trim(kv[0], ` '"`)] = strings.Trim(kv[1], ` '"`)
		}
		if u, ok := link.Params["url"]; ok {
			link.URL = u
		}
		link.Key = cmp.Or(link.Params["rel"], link.URL)
		if i, ok := index[link.Key]; ok {
			links[i] = link
			continue
		}
		index[link.Key] = len(links)
		links = append(links, link)
	}
	return links
}

// decode gives the text of data in enc, with U+FFFD for the bytes that enc cannot decode.
func decode(enc encoding.Encoding, data []byte) string {
	text, err := enc.NewDecoder().Bytes(data)
	if err != nil {
		return strings.ToValidUTF8(string(data), "\uFFFD")
	}
	return string(text)
}

// strictDecode gives the text of data in enc, or the error of the decoder. Python's UTF-16
// and UTF-32 decoders refuse a malformed code unit, and x/text replaces it with U+FFFD
// (ADR 0038).
func strictDecode(enc encoding.Encoding, data []byte) ([]byte, error) {
	if enc == unicode.UTF8 && !utf8.Valid(data) {
		return nil, errors.New("invalid UTF-8")
	}
	return enc.NewDecoder().Bytes(data)
}

// guessJSONUTF is `guess_json_utf` of httpx/_utils.py. JSON starts with two ASCII
// characters, so the BOM, and the count and the place of the null bytes, give the
// encoding. It gives nil when it detects none. skipBOM is true for "utf-8-sig", where the
// decoder drops the BOM. data must have at least 4 bytes.
func guessJSONUTF(data []byte) (enc encoding.Encoding, skipBOM bool) {
	sample := data[:4]
	switch {
	case bytes.Equal(sample, []byte{0xFF, 0xFE, 0x00, 0x00}),
		bytes.Equal(sample, []byte{0x00, 0x00, 0xFE, 0xFF}):
		return utf32.UTF32(utf32.LittleEndian, utf32.ExpectBOM), false
	case bytes.HasPrefix(sample, []byte{0xEF, 0xBB, 0xBF}):
		return unicode.UTF8, true
	case bytes.HasPrefix(sample, []byte{0xFF, 0xFE}), bytes.HasPrefix(sample, []byte{0xFE, 0xFF}):
		return unicode.UTF16(unicode.LittleEndian, unicode.ExpectBOM), false
	}
	switch bytes.Count(sample, []byte{0}) {
	case 0:
		return unicode.UTF8, false
	case 2:
		if sample[0] == 0 && sample[2] == 0 {
			return unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM), false
		}
		if sample[1] == 0 && sample[3] == 0 {
			return unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM), false
		}
	case 3:
		if sample[0] == 0 && sample[1] == 0 && sample[2] == 0 {
			return utf32.UTF32(utf32.BigEndian, utf32.IgnoreBOM), false
		}
		if sample[1] == 0 && sample[2] == 0 && sample[3] == 0 {
			return utf32.UTF32(utf32.LittleEndian, utf32.IgnoreBOM), false
		}
	}
	return nil, false
}

// ClientError is `httpx.HTTPStatusError`: the error of `raise_for_status`. Our client got
// a status that is not 2xx from another server.
type ClientError struct {
	Response *Response
}

// Error gives the message of httpx's HTTPStatusError: the kind of status, the status, the
// URL, the redirect location if any, and a link to a description of the status.
func (e *ClientError) Error() string {
	resp := e.Response
	errorType := "Invalid status code"
	switch resp.StatusCode / 100 {
	case 1:
		errorType = "Informational response"
	case 3:
		errorType = "Redirect response"
	case 4:
		errorType = "Client error"
	case 5:
		errorType = "Server error"
	}
	msg := fmt.Sprintf("%s '%d %s' for url '%s'\n", errorType, resp.StatusCode, resp.Reason, resp.URL)
	switch resp.StatusCode {
	case 301, 302, 303, 307, 308:
		if location := resp.Header.Get("Location"); location != "" {
			msg += fmt.Sprintf("Redirect location: '%s'\n", location)
		}
	}
	return msg + fmt.Sprintf("For more information check: https://httpstatuses.com/%d", resp.StatusCode)
}

// IsHTTPError is `except httpx.HTTPError`. It is true for a ClientError and for a
// transport error. It is also true when the context of the request is done, because
// net/http wraps the context error in a *url.Error. Test ctx.Err() first to tell them apart.
func IsHTTPError(err error) bool {
	var clientErr *ClientError
	var urlErr *url.Error
	return errors.As(err, &clientErr) || errors.As(err, &urlErr)
}

// PORT STATUS: confidence=medium todos=3
