// Package provider defines the plugin seam between the gateway core and one
// upstream provider.
//
// @file      internal/provider/opencode_tls_test.go
// @for       The Bun ClientHello's JA3, the guard the shaped client keeps, and the proxy tunnel it opens.
// @uses      bufio, context, errors, fmt, io, net, net/http, net/textproto, net/url, strconv, strings, testing, utls.
// @reason    The upstream's gate is the handshake itself: a Go client with the CLI's exact headers and body answers 429 while the Bun fingerprint answers 200 from the same address (measured 2026-11-23). These tests pin the extension order the JA3 encodes, that shaping keeps the shared dialer rather than replacing it, and that a proxy's CONNECT is spoken before the handshake so the pool path is not a silent direct dial.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-11-23
package provider

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	utls "github.com/refraction-networking/utls"
)

// openCodeJA3 renders the JA3 string for a ClientHello spec. JA3 reads the
// legacy version (TLS 1.2's 771) rather than the supported_versions extension,
// so the first field is fixed at that value for a TLS 1.3 client.
func openCodeJA3(spec *utls.ClientHelloSpec) string {
	ciphers := make([]string, len(spec.CipherSuites))
	for index, suite := range spec.CipherSuites {
		ciphers[index] = strconv.Itoa(int(suite))
	}
	extensions := make([]string, len(spec.Extensions))
	var curves, points []string
	for index, extension := range spec.Extensions {
		extensions[index] = strconv.Itoa(int(openCodeExtensionID(extension)))
		switch typed := extension.(type) {
		case *utls.SupportedCurvesExtension:
			for _, curve := range typed.Curves {
				curves = append(curves, strconv.Itoa(int(curve)))
			}
		case *utls.SupportedPointsExtension:
			for _, point := range typed.SupportedPoints {
				points = append(points, strconv.Itoa(int(point)))
			}
		}
	}
	return fmt.Sprintf("%d,%s,%s,%s,%s",
		utls.VersionTLS12,
		strings.Join(ciphers, "-"),
		strings.Join(extensions, "-"),
		strings.Join(curves, "-"),
		strings.Join(points, "-"))
}

// openCodeExtensionID names the wire id of the concrete extensions this
// connector uses. uTLS's TLSExtension interface does not expose it, and the
// test's job is to pin the order, so the mapping is explicit rather than
// derived from a type switch the production code could silently change.
func openCodeExtensionID(extension utls.TLSExtension) uint16 {
	switch extension.(type) {
	case *utls.SNIExtension:
		return 0
	case *utls.ExtendedMasterSecretExtension:
		return 23
	case *utls.RenegotiationInfoExtension:
		return 65281
	case *utls.SupportedCurvesExtension:
		return 10
	case *utls.SupportedPointsExtension:
		return 11
	case *utls.SessionTicketExtension:
		return 35
	case *utls.ALPNExtension:
		return 16
	case *utls.StatusRequestExtension:
		return 5
	case *utls.SignatureAlgorithmsExtension:
		return 13
	case *utls.SCTExtension:
		return 18
	case *utls.KeyShareExtension:
		return 51
	case *utls.PSKKeyExchangeModesExtension:
		return 45
	case *utls.SupportedVersionsExtension:
		return 43
	default:
		return 0
	}
}

// TestOpenCodeClientHello_MatchesTheBunJA3 pins the measured fingerprint. The
// order is the identity: reordering extensions or cipher suites changes the
// value the upstream reads even when the set is identical.
func TestOpenCodeClientHello_MatchesTheBunJA3(t *testing.T) {
	const want = "771,4867-4865-4866-52393-52392-49195-49199-49196-49200-49161-49171-49162-49172-156-157-47-53,0-23-65281-10-11-35-16-5-13-18-51-45-43,29-23-24,1"
	if got := openCodeJA3(openCodeClientHello()); got != want {
		t.Fatalf("ClientHello JA3 = %s, want the Bun fingerprint %s", got, want)
	}
}

// TestOpenCodeShapeClient_KeepsTheGuardAndDropsTheStaticProxy pins the two
// properties the pool depends on: the shaped transport dials through the base
// client's dialer, and it does not let Go's transport add a proxy tunnel of its
// own on top of the one the connector opens.
func TestOpenCodeShapeClient_KeepsTheGuardAndDropsTheStaticProxy(t *testing.T) {
	connector := NewOpenCode(opencodeEntry("https://opencode.ai", "openai"))
	dialed := ""
	baseTransport := &http.Transport{
		ForceAttemptHTTP2: true,
	}
	baseTransport.DialContext = func(_ context.Context, _ string, addr string) (net.Conn, error) {
		dialed = addr
		return nil, errors.New("test dial")
	}
	base := &http.Client{Transport: baseTransport}
	proxy, err := url.Parse("http://proxy.example.com:8080")
	if err != nil {
		t.Fatalf("parsing the proxy: %v", err)
	}
	shaped, err := connector.ShapeClient(base, proxy)
	if err != nil {
		t.Fatalf("ShapeClient() error = %v", err)
	}
	transport, ok := shaped.Transport.(*http.Transport)
	if !ok {
		t.Fatal("ShapeClient() returned a client without an http.Transport")
	}
	if transport.Proxy != nil {
		t.Fatal("the shaped transport kept a Proxy function, want the connector's own tunnel")
	}
	if transport.ForceAttemptHTTP2 {
		t.Fatal("the shaped transport kept HTTP/2, want the CLI's HTTP/1.1 handshake")
	}
	if transport.DialTLSContext == nil {
		t.Fatal("the shaped transport has no TLS dialer")
	}
	if shaped.CheckRedirect == nil {
		t.Fatal("ShapeClient() left the redirect policy to Go's default")
	}
	if err := shaped.CheckRedirect(nil, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("CheckRedirect() = %v, want the no-follow rule", err)
	}
	if _, err := transport.DialTLSContext(context.Background(), "tcp", "opencode.ai:443"); err == nil {
		t.Fatal("DialTLSContext() succeeded against a failing test dialer")
	}
	if dialed != "proxy.example.com:8080" {
		t.Fatalf("dialed %q, want the guard's dialer to see the proxy address", dialed)
	}
}

// TestOpenCodeShapeClient_RefusesUnshapeableBases pins the loud refusal: a
// client with no transport, or one carrying a transport that cannot be cloned,
// must not silently fall back to an unshaped dial.
func TestOpenCodeShapeClient_RefusesUnshapeableBases(t *testing.T) {
	connector := NewOpenCode(opencodeEntry("https://opencode.ai", "openai"))
	if _, err := connector.ShapeClient(nil, nil); err == nil {
		t.Fatal("ShapeClient(nil) succeeded, want a refusal")
	}
	if _, err := connector.ShapeClient(&http.Client{}, nil); err == nil {
		t.Fatal("ShapeClient() accepted a client without a transport, want a refusal")
	}
}
