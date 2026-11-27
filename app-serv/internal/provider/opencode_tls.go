// Package provider defines the plugin seam between the gateway core and one
// upstream provider.
//
// @file      internal/provider/opencode_tls.go
// @for       The TLS client identity the OpenCode upstream fingerprints, and the client that presents it.
// @uses      crypto/tls, encoding/base64, github.com/refraction-networking/utls, net, net/http, net/textproto, net/url, strconv, strings, time.
// @reason    OpenCode's gate is not only a header: the same headers and body sent over Go's own ClientHello answer 429 while the Bun-built CLI's handshake answers 200 from the same address (measured 2026-11-23). The identity therefore belongs to the connector that already owns the CLI's User-Agent and session, not to shared transport code. A connector-shaped client keeps the shared dialer, so the egress guard still sees every address, and it performs the proxy CONNECT itself because Go's transport applies its own TLS to a tunnel and offers no hook to replace that handshake.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-11-23
package provider

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"

	utls "github.com/refraction-networking/utls"
)

// openCodeConnectTimeout bounds the proxy's CONNECT exchange. The shared dialer
// carries the same bound for the TCP connect, but a proxy that accepts the
// connection and never answers would otherwise hold the attempt until its
// overall deadline.
const openCodeConnectTimeout = 10 * time.Second

// ShapeClient implements provider.TransportShaper. The returned client presents
// the Bun ClientHello the official CLI sends, over the base client's dialer so
// the egress guard still validates the address actually reached.
//
// The transport dials the tunnel itself: Go's http.Transport applies its own
// crypto/tls handshake to a proxied HTTPS target, and DialTLSContext is not
// consulted on that path. Disabling Proxy and shaping the dial is what lets one
// ClientHello travel both direct and through the pool.
func (c *OpenCode) ShapeClient(base *http.Client, proxy *url.URL) (*http.Client, error) {
	if base == nil {
		return nil, errors.New("opencode: the shared upstream client is required")
	}
	transport, ok := base.Transport.(*http.Transport)
	if !ok {
		return nil, errors.New("opencode: the shared client carries no transport to shape")
	}
	clone := transport.Clone()
	clone.Proxy = nil
	clone.OnProxyConnectResponse = nil
	clone.ForceAttemptHTTP2 = false
	clone.TLSNextProto = nil
	dial := clone.DialContext
	if dial == nil {
		plain := &net.Dialer{Timeout: openCodeConnectTimeout, KeepAlive: 30 * time.Second}
		dial = plain.DialContext
	}
	clone.DialTLSContext = openCodeDialTLS(dial, proxy)
	// The base client's redirect policy travels with the shaped client, and a
	// base that states none gets the gateway's no-follow rule rather than Go's
	// default: a followed redirect would hand the connector's identity headers
	// to whatever host the upstream named.
	checkRedirect := base.CheckRedirect
	if checkRedirect == nil {
		checkRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	return &http.Client{Transport: clone, CheckRedirect: checkRedirect}, nil
}

// openCodeDialFunc is the shared dialer's own shape, named so the tunnel code
// and the transport hook cannot drift apart.
type openCodeDialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// openCodeDialTLS opens the destination (through the proxy when one is named),
// then performs the Bun handshake over that connection.
func openCodeDialTLS(dial openCodeDialFunc, proxy *url.URL) openCodeDialFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := openCodeDialRaw(ctx, dial, network, addr, proxy)
		if err != nil {
			return nil, err
		}
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("opencode: the upstream address %q is not host:port: %w", addr, err)
		}
		config := &utls.Config{
			ServerName: host,
			NextProtos: []string{"http/1.1"},
			MinVersion: utls.VersionTLS13,
		}
		shaped := utls.UClient(conn, config, utls.HelloCustom)
		if err := shaped.ApplyPreset(openCodeClientHello()); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("opencode: the client hello could not be applied: %w", err)
		}
		handshakeCtx, cancel := openCodeConnectContext(ctx)
		defer cancel()
		if err := shaped.HandshakeContext(handshakeCtx); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("opencode: the TLS handshake failed: %w", err)
		}
		return shaped, nil
	}
}

// openCodeDialRaw reaches the destination, opening a CONNECT tunnel when a
// proxy is named. An HTTPS proxy is itself wrapped in TLS before the CONNECT,
// which is the one handshake here that is not the fingerprint the target reads.
func openCodeDialRaw(ctx context.Context, dial openCodeDialFunc, network, addr string, proxy *url.URL) (net.Conn, error) {
	if proxy == nil {
		return dial(ctx, network, addr)
	}
	proxyAddr := proxy.Host
	if proxy.Port() == "" {
		port := "80"
		if strings.EqualFold(proxy.Scheme, "https") {
			port = "443"
		}
		proxyAddr = net.JoinHostPort(proxy.Hostname(), port)
	}
	conn, err := dial(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, fmt.Errorf("opencode: the proxy %s could not be reached: %w", proxyAddr, err)
	}
	if strings.EqualFold(proxy.Scheme, "https") {
		tunnel := tls.Client(conn, &tls.Config{ServerName: proxy.Hostname(), MinVersion: tls.VersionTLS12})
		if err := tunnel.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("opencode: the proxy TLS handshake failed: %w", err)
		}
		conn = tunnel
	}
	tunneled, err := openCodeProxyConnect(ctx, conn, addr, proxy)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return tunneled, nil
}

// openCodeConnectContext bounds a handshake to the connect deadline, or to what
// is left of the attempt when that is shorter.
func openCodeConnectContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < openCodeConnectTimeout {
		return context.WithDeadline(ctx, deadline)
	}
	return context.WithTimeout(ctx, openCodeConnectTimeout)
}

// openCodeProxyConnect performs the CONNECT exchange and returns a connection
// whose reads start after the proxy's answer. The reader is kept because the
// proxy may have buffered the first target bytes behind its headers.
func openCodeProxyConnect(ctx context.Context, conn net.Conn, target string, proxy *url.URL) (net.Conn, error) {
	deadline := time.Now().Add(openCodeConnectTimeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, fmt.Errorf("opencode: the proxy deadline could not be set: %w", err)
	}
	var request strings.Builder
	request.WriteString("CONNECT ")
	request.WriteString(target)
	request.WriteString(" HTTP/1.1\r\nHost: ")
	request.WriteString(target)
	request.WriteString("\r\n")
	if proxy.User != nil {
		password, _ := proxy.User.Password()
		token := base64.StdEncoding.EncodeToString([]byte(proxy.User.Username() + ":" + password))
		request.WriteString("Proxy-Authorization: Basic ")
		request.WriteString(token)
		request.WriteString("\r\n")
	}
	request.WriteString("\r\n")
	if _, err := io.WriteString(conn, request.String()); err != nil {
		return nil, &ProxyTunnelError{Err: fmt.Errorf("opencode: the proxy CONNECT could not be sent: %w", err)}
	}
	reader := bufio.NewReader(conn)
	parser := textproto.NewReader(reader)
	status, err := parser.ReadLine()
	if err != nil {
		return nil, &ProxyTunnelError{Err: fmt.Errorf("opencode: the proxy CONNECT answer could not be read: %w", err)}
	}
	code := 0
	if fields := strings.Fields(status); len(fields) >= 2 {
		code, _ = strconv.Atoi(fields[1])
	}
	if code != http.StatusOK {
		return nil, &ProxyTunnelError{Status: code, Err: fmt.Errorf("opencode: the proxy answered %q", status)}
	}
	if _, err := parser.ReadMIMEHeader(); err != nil {
		return nil, &ProxyTunnelError{Err: fmt.Errorf("opencode: the proxy CONNECT headers could not be read: %w", err)}
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return nil, fmt.Errorf("opencode: the proxy deadline could not be cleared: %w", err)
	}
	return &openCodeTunnel{Conn: conn, reader: reader}, nil
}

// openCodeTunnel is the proxy connection with its buffered reader in front, so
// a byte the proxy read past its headers is not lost.
type openCodeTunnel struct {
	net.Conn
	reader *bufio.Reader
}

// Read continues from the proxy's buffered reader.
func (t *openCodeTunnel) Read(p []byte) (int, error) { return t.reader.Read(p) }
