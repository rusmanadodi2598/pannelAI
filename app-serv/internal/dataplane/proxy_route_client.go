// Package dataplane routes a client request through the gateway: it resolves the
// model string, picks an upstream endpoint and key, translates the wire format,
// and performs the outbound call.
//
// @file      internal/dataplane/proxy_route_client.go
// @for       The per-candidate client cache, the connector-shaped client a TLS gate needs, and the direct path those two share.
// @uses      internal/provider, errors, net/http, net/url.
// @reason    The walk and the shaped transport are two different jobs: proxy_route.go owns which candidate is tried and this file owns how that candidate's client is built and reused. A connector that declares a TLS identity gets its own cached client per provider and proxy, so the fingerprint travels the pool without a second walk, and the direct path asks the shared client's own Proxy function before shaping so a static route is not silently dropped.
// @author    Dodi Rusmana <rusmanadodi@kentangtech.com>
// @layer     service
// @stability stable
// @since     2026-11-23
package dataplane

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/rusmanadodi2598/pannelAI/app-serv/internal/provider"
)

// direct performs one request outside the pool walk: the shared client as it
// is, or the connector's shaped client for the same destination. A shaped client
// needs the proxy the shared client's own route would have chosen, because the
// shaped transport opens the tunnel itself.
func (d *ProxyDialer) direct(request *http.Request, providerID string, shaper provider.TransportShaper) (*http.Response, error) {
	if shaper == nil {
		return d.client.Do(request)
	}
	proxy, err := d.staticProxy(request)
	if err != nil {
		return nil, err
	}
	client, err := d.shapedClientFor(providerID, shaper, proxy)
	if err != nil {
		return nil, err
	}
	return client.Do(request)
}

// staticProxy asks the shared client's own route which proxy this request
// would take, so a shaped call keeps the settings.network decision the
// unshaped path already honours.
func (d *ProxyDialer) staticProxy(request *http.Request) (*url.URL, error) {
	transport, ok := d.client.Transport.(*http.Transport)
	if !ok || transport.Proxy == nil {
		return nil, nil
	}
	return transport.Proxy(request)
}

// shapedClientFor builds (or reuses) the connector's client for one provider
// and one proxy. The key names both, because one provider's fingerprint must
// not be handed a client built for another, and one proxy's connections must
// not be reused for another's.
func (d *ProxyDialer) shapedClientFor(providerID string, shaper provider.TransportShaper, proxy *url.URL) (*http.Client, error) {
	if proxy != nil && proxy.Host == "" {
		return nil, errors.New("the proxy candidate has no address")
	}
	return d.cachedClient(shapedClientKey(providerID, proxy), func() (*http.Client, error) {
		return shaper.ShapeClient(d.client, proxy)
	})
}

// shapedClientKey names a shaped client. The prefix keeps it distinct from a
// plain candidate key, which is the candidate's own URL.
func shapedClientKey(providerID string, proxy *url.URL) string {
	if proxy == nil {
		return "shaped\x00" + providerID + "\x00direct"
	}
	return "shaped\x00" + providerID + "\x00" + proxy.String()
}

// cachedClient returns the client cached under key, building it once. The cap
// and the eviction order are shared with the plain proxy clients, so a rotating
// pool cannot keep removed candidates' sockets alive forever.
func (d *ProxyDialer) cachedClient(key string, build func() (*http.Client, error)) (*http.Client, error) {
	d.transportMu.Lock()
	cached, ok := d.transports[key]
	d.transportMu.Unlock()
	if ok {
		return cached, nil
	}
	client, err := build()
	if err != nil {
		return nil, err
	}

	d.transportMu.Lock()
	defer d.transportMu.Unlock()
	if d.transports == nil {
		d.transports = make(map[string]*http.Client, maxProxyTransports)
	}
	if existing, ok := d.transports[key]; ok {
		// Another request cached the same client while this one built.
		client.CloseIdleConnections()
		return existing, nil
	}
	d.transports[key] = client
	d.transportOrder = append(d.transportOrder, key)
	for len(d.transportOrder) > maxProxyTransports {
		oldest := d.transportOrder[0]
		d.transportOrder = d.transportOrder[1:]
		evicted, present := d.transports[oldest]
		if !present {
			continue
		}
		delete(d.transports, oldest)
		evicted.CloseIdleConnections()
	}
	return client, nil
}
