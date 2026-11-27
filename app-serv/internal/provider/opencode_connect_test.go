// Package provider defines the plugin seam between the gateway core and one
// upstream provider.
//
// @file      internal/provider/opencode_connect_test.go
// @for       The CONNECT tunnel the shaped client opens, its refusal, and the bytes a proxy buffers behind its answer.
// @uses      bufio, context, errors, io, net, net/textproto, net/url, testing.
// @reason    Go's transport will not run the connector's TLS dialer through an HTTP proxy, so the connector speaks CONNECT itself. These tests pin that exchange apart from the JA3 and shaping rules: the target is named, a refusal is the walk's typed failure, and a byte the proxy read past its headers reaches the TLS client.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-11-23
package provider

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/textproto"
	"net/url"
	"testing"
)

// TestOpenCodeProxyConnect_ReadsTheAnswerAndKeepsBufferedBytes pins the tunnel:
// the CONNECT line names the target, and a byte the proxy buffered behind its
// headers is still readable by the TLS client.
func TestOpenCodeProxyConnect_ReadsTheAnswerAndKeepsBufferedBytes(t *testing.T) {
	client, server := net.Pipe()
	defer server.Close()
	seen := make(chan string, 1)
	go func() {
		reader := bufio.NewReader(server)
		parser := textproto.NewReader(reader)
		line, err := parser.ReadLine()
		if err != nil {
			seen <- "read error: " + err.Error()
			return
		}
		if _, err := parser.ReadMIMEHeader(); err != nil {
			seen <- "header error: " + err.Error()
			return
		}
		seen <- line
		_, _ = io.WriteString(server, "HTTP/1.1 200 Connection established\r\n\r\nnext")
	}()
	tunneled, err := openCodeProxyConnect(context.Background(), client, "opencode.ai:443", &url.URL{Scheme: "http"})
	if err != nil {
		t.Fatalf("openCodeProxyConnect() error = %v", err)
	}
	defer tunneled.Close()
	if line := <-seen; line != "CONNECT opencode.ai:443 HTTP/1.1" {
		t.Fatalf("proxy read %q, want the target CONNECT", line)
	}
	buffer := make([]byte, 4)
	if _, err := io.ReadFull(tunneled, buffer); err != nil {
		t.Fatalf("reading the buffered bytes: %v", err)
	}
	if string(buffer) != "next" {
		t.Fatalf("buffered bytes = %q, want next", string(buffer))
	}
}

// TestOpenCodeProxyConnect_ReportsARefusalAsATunnelError pins the walk's
// contract: a refused CONNECT is the pool's failure, not the upstream's, so it
// must arrive as the typed error the data plane fails over on.
func TestOpenCodeProxyConnect_ReportsARefusalAsATunnelError(t *testing.T) {
	client, server := net.Pipe()
	defer server.Close()
	go func() {
		reader := bufio.NewReader(server)
		parser := textproto.NewReader(reader)
		if _, err := parser.ReadLine(); err != nil {
			return
		}
		if _, err := parser.ReadMIMEHeader(); err != nil {
			return
		}
		_, _ = io.WriteString(server, "HTTP/1.1 407 Proxy Authentication Required\r\n\r\n")
	}()
	_, err := openCodeProxyConnect(context.Background(), client, "opencode.ai:443", &url.URL{Scheme: "http"})
	if err == nil {
		t.Fatal("openCodeProxyConnect() accepted a refused CONNECT")
	}
	var tunnel *ProxyTunnelError
	if !errors.As(err, &tunnel) {
		t.Fatalf("openCodeProxyConnect() error = %v, want a *ProxyTunnelError", err)
	}
	if tunnel.Status != 407 {
		t.Fatalf("tunnel status = %d, want the proxy's 407", tunnel.Status)
	}
}
