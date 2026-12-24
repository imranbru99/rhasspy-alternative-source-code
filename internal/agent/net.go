// Package agent holds the network client for outgoing requests.
package agent

import (
	"bytes"
	"errors"
	"net"
	"net/http"
	"syscall"
	"time"
)

// Client returns an HTTP client that refuses private addresses unless allowed.
func Client(allowPrivate bool, timeout time.Duration) *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second}
	if !allowPrivate {
		d.Control = func(_, addr string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(addr)
			if err != nil {
				return err
			}
			if !publicIP(net.ParseIP(host)) {
				return errors.New("private and local addresses are blocked")
			}
			return nil
		}
	}
	return &http.Client{Timeout: timeout, Transport: &http.Transport{DialContext: d.DialContext, TLSHandshakeTimeout: 10 * time.Second, ForceAttemptHTTP2: true}}
}

func publicIP(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		return v4[0] != 0 && !(v4[0] == 100 && v4[1]&0xc0 == 64) && v4[0] < 240
	}
	return !bytes.HasPrefix(ip, []byte{0x00, 0x64, 0xff, 0x9b})
}
