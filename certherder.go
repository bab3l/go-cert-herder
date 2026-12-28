// Package certherder is a client for the cert-herder API.
//
// [New] makes a [Client]. Its services, such as CertificatesAPI, are generated
// from the server's OpenAPI document; the helpers for errors, pages, jobs and
// versions are written by hand.
package certherder

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// LibraryVersion is the version of this module.
const LibraryVersion = "0.1.0"

const (
	defaultRetries = 3
	defaultTimeout = 2 * time.Minute
)

// Client is a client for one server and one API key. It is safe for concurrent
// use as long as its configuration is not changed.
type Client struct {
	*APIClient
}

// Option changes how [New] builds a client.
type Option func(*options)

type options struct {
	httpClient *http.Client
	userAgent  string
	retries    int
	debug      bool
}

// WithHTTPClient sets the HTTP client, for example for its transport's TLS
// settings. It is copied, not changed. Its Timeout covers a request with all its
// retries and the waits between them, not each attempt; 0 means no limit, so
// that only the context ends a request. Without this option, the timeout is two
// minutes.
func WithHTTPClient(c *http.Client) Option {
	return func(o *options) { o.httpClient = c }
}

// WithUserAgent puts product, such as "terraform-provider-certherder/0.1.0",
// before the library's own User-Agent.
func WithUserAgent(product string) Option {
	return func(o *options) { o.userAgent = product + " " + o.userAgent }
}

// WithRetries sets how often a request that is safe to repeat is sent again
// after a connection error or a 429, 502, 503 or 504. The default is 3, and 0
// turns retries off. All attempts and waits share one timeout: that of the HTTP
// client (see [WithHTTPClient]) and the context's deadline.
func WithRetries(n int) Option {
	return func(o *options) { o.retries = n }
}

// WithDebug logs the method, URL, status and headers of each request, without
// credential headers and without bodies.
func WithDebug(debug bool) Option {
	return func(o *options) { o.debug = debug }
}

// New returns a client for the server at serverURL, such as
// "https://certs.example.com". The URL may have a path, if a proxy serves
// cert-herder below one. The key is sent only to that host, and redirects are
// not followed.
func New(serverURL, apiKey string, opts ...Option) (*Client, error) {
	u, err := url.Parse(serverURL)
	if err != nil {
		// The error of url.Parse repeats the URL, which may hold a password.
		return nil, errors.New("certherder: the server URL cannot be parsed")
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("certherder: the server URL must be http or https, with a host and without user, query or fragment")
	}
	if apiKey == "" || strings.ContainsFunc(apiKey, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return nil, errors.New("certherder: the API key is empty or has spaces or control characters")
	}

	o := options{userAgent: "go-cert-herder/" + LibraryVersion, retries: defaultRetries}
	for _, opt := range opts {
		opt(&o)
	}

	httpClient := http.Client{Timeout: defaultTimeout}
	if o.httpClient != nil {
		httpClient = *o.httpClient
	}
	base := httpClient.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	httpClient.Transport = &retryTransport{
		base:    &authTransport{base: base, scheme: u.Scheme, host: u.Host, key: func() string { return apiKey }},
		retries: o.retries,
	}
	if httpClient.CheckRedirect == nil {
		httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}

	cfg := NewConfiguration()
	cfg.Servers = ServerConfigurations{{URL: strings.TrimRight(u.String(), "/")}}
	cfg.HTTPClient = &httpClient
	cfg.UserAgent = o.userAgent
	cfg.Debug = o.debug
	return &Client{APIClient: NewAPIClient(cfg)}, nil
}

// authTransport adds the API key to requests for the client's server.
type authTransport struct {
	base         http.RoundTripper
	scheme, host string
	// A function, so that printing the client cannot show the key.
	key func() string
}

func (t *authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme == t.scheme && req.URL.Host == t.host {
		req = req.Clone(req.Context())
		req.Header.Set("X-API-Key", t.key())
	}
	return t.base.RoundTrip(req)
}
