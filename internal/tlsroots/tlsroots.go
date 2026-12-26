// Package tlsroots is HTTPS for a card app. The Q2's firmware has no CA bundle, so the app carries
// Mozilla's, as curl publishes it (cacert.pem, MPL-2.0, https://curl.se/docs/caextract.html).
//
// A Q2 whose clock was never set reads a date years in the past, and every certificate would be
// "not yet valid". Until the clock looks right, certificates are checked at the time a plain-HTTP
// Date header gives instead (DateURL), asked at most once a minute. That header isn't
// authenticated, so it can only move the time forward from the bundle's own date (Floor): a forged
// one can't bring back a certificate that had expired before the bundle was made.
package tlsroots

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"net"
	"net/http"
	"sync"
	"time"
)

//go:embed cacert.pem
var bundle []byte

// DateURL answers plain HTTP with a Date header.
var DateURL = "http://itunes.apple.com/"

var roots = sync.OnceValue(func() *x509.CertPool {
	p := x509.NewCertPool()
	p.AppendCertsFromPEM(bundle)
	return p
})

var clockNow = time.Now // the system clock; tests put a clock never set in its place

var clock struct {
	sync.Mutex
	offset time.Duration
	asked  time.Time
}

// Floor is the bundle's date, from its "Certificate data from Mozilla as of:" line: no certificate
// is checked at a time before it.
var Floor = sync.OnceValue(func() time.Time {
	const mark = "## Certificate data from Mozilla as of: "
	if i := bytes.Index(bundle, []byte(mark)); i >= 0 {
		line, _, _ := bytes.Cut(bundle[i+len(mark):], []byte("\n"))
		if t, err := time.Parse("Mon Jan 2 15:04:05 2006 MST", string(bytes.TrimSpace(line))); err == nil {
			return t
		}
	}
	return time.Date(2026, time.October, 20, 0, 0, 0, 0, time.UTC) // the bundle shipped with v0.9
})

// Now is the time certificates are checked at: the system clock once it reads after Floor, else
// the clock corrected by the last Date header heard, never before Floor. Qobuz's request_ts uses it
// too.
func Now() time.Time {
	now := clockNow()
	if now.After(Floor()) {
		return now
	}
	clock.Lock()
	defer clock.Unlock()
	if clock.offset == 0 && now.Sub(clock.asked) > time.Minute || clock.asked.IsZero() {
		clock.asked = now
		c := &http.Client{Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		if resp, err := c.Head(DateURL); err == nil {
			resp.Body.Close()
			if d, err := http.ParseTime(resp.Header.Get("Date")); err == nil {
				clock.offset = d.Sub(clockNow())
			}
		}
	}
	if t := clockNow().Add(clock.offset); t.After(Floor()) {
		return t
	}
	return Floor()
}

// Config verifies servers against the bundle, at Now.
func Config() *tls.Config {
	return &tls.Config{RootCAs: roots(), Time: Now, MinVersion: tls.VersionTLS12}
}

// Transport is an HTTP transport for the Q2: the bundle, IPv4 only (the kernel has no IPv6), and
// timeouts for each step, so a dead Wi-Fi is noticed. There is no total timeout: a client sets one
// when it wants it, and a download watches for stalls itself.
func Transport() *http.Transport {
	d := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	return &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return d.DialContext(ctx, "tcp4", addr)
		},
		TLSClientConfig:       Config(),
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       60 * time.Second,
		MaxIdleConnsPerHost:   2,
		ForceAttemptHTTP2:     true,
	}
}
