package llm

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// Source gives a firm's model client: nil when the model is off for that firm.
type Source func(ctx context.Context, firmID int64) (*Client, error)

// Options for a client made from a firm's saved settings.
type Options struct {
	// BlockPrivate refuses private, loopback, link-local (cloud metadata) and other internal
	// addresses, checked on every connection, so a changed DNS answer cannot reach them (web mode).
	BlockPrivate bool
}

// NewWith is New with options.
func NewWith(rawURL, model, key string, o Options) *Client {
	c := New(rawURL, model, key)
	if c != nil && o.BlockPrivate {
		dialer := &net.Dialer{Timeout: 30 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			if ip, err := netip.ParseAddr(host); err != nil || internal(ip) {
				return ErrInternalAddress
			}
			return nil
		}}
		c.http.Transport = &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 30 * time.Second}
	}
	return c
}

// ErrInternalAddress is returned for a model server on a private or internal address in web mode.
var ErrInternalAddress = errors.New("llm: the address is private or internal, which is not allowed on the web server")

// CheckURL checks a model server's address before it is saved: https only, except
// http://localhost (or 127.0.0.1, [::1]) when the server runs offline; no user name or password
// in it; in web mode, no private or internal address.
func CheckURL(ctx context.Context, raw string, offline bool) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.Opaque != "" {
		return errors.New("is not a web address such as https://models.example.com")
	}
	if u.User != nil {
		return errors.New("must not hold a user name or password; enter the API key in its own box")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return errors.New("must not have a query (?) or fragment (#)")
	}
	host := u.Hostname()
	local := strings.EqualFold(host, "localhost")
	if ip, err := netip.ParseAddr(host); err == nil && ip.Unmap().IsLoopback() {
		local = true
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !offline || !local {
			return errors.New("must start with https:// (http:// is allowed only for localhost on the offline app)")
		}
	default:
		return errors.New("must start with https://")
	}
	if offline {
		return nil
	}
	if local {
		return ErrInternalAddress
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return fmt.Errorf("cannot be found (%s does not resolve)", host)
	}
	for _, ip := range ips {
		if internal(ip) {
			return ErrInternalAddress
		}
	}
	return nil
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// internal reports whether an address is not a public one.
func internal(ip netip.Addr) bool {
	ip = ip.Unmap()
	return !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() || cgnat.Contains(ip) ||
		(ip.Is4() && ip.As4()[0] == 0)
}
