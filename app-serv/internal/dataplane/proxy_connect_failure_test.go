// Package dataplane routes a client request through the gateway: it resolves the
// model string, picks an upstream endpoint and key, translates the wire format,
// and performs the outbound call.
//
// @file      internal/dataplane/proxy_connect_failure_test.go
// @for       The classification that separates a proxy's dial failure from a destination's answer.
// @uses      internal/provider, crypto/x509, errors, net, net/url, testing.
// @reason    The walk only spends the next candidate when the failure happened before the wire was reached. Misreading a destination's TLS answer as a dial failure repeats a request the upstream already received, so the boundary is pinned separately from the walk it guards.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-09-26
package dataplane

import (
	"crypto/x509"
	"errors"
	"net"
	"net/url"
	"testing"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/provider"
)

func TestIsProxyConnectFailure(t *testing.T) {
	opErr := &net.OpError{Op: "dial", Err: errors.New("connection refused")}
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "a dial error through the proxy",
			err:  &url.Error{Op: "Post", URL: "http://proxy", Err: opErr},
			want: true,
		},
		{
			name: "a timeout at the proxy",
			err:  &url.Error{Op: "Post", URL: "http://proxy", Err: &timeoutNetError{}},
			want: true,
		},
		{
			name: "a TLS failure the destination answered for",
			err:  &url.Error{Op: "Post", URL: "http://proxy", Err: x509.UnknownAuthorityError{}},
			want: false,
		},
		{
			name: "a shaped tunnel the proxy refused",
			err:  &url.Error{Op: "Post", URL: "https://opencode.ai", Err: &provider.ProxyTunnelError{Status: 407}},
			want: true,
		},
		{
			name: "a plain error carries no dial evidence",
			err:  errors.New("something else"),
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isProxyConnectFailure(tc.err); got != tc.want {
				t.Fatalf("isProxyConnectFailure(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

type timeoutNetError struct{}

func (timeoutNetError) Error() string   { return "i/o timeout" }
func (timeoutNetError) Timeout() bool   { return true }
func (timeoutNetError) Temporary() bool { return true }
