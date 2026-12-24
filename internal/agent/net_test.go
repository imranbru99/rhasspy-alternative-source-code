package agent

import (
	"net"
	"strings"
	"testing"
	"time"
)

func TestPrivateAddressesBlocked(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "10.1.1.1", "169.254.169.254", "::1", "0.0.0.0", "100.64.0.1", "::ffff:192.168.0.1"} {
		if publicIP(net.ParseIP(ip)) {
			t.Errorf("%s must be blocked", ip)
		}
	}
	if !publicIP(net.ParseIP("1.1.1.1")) {
		t.Error("public address refused")
	}
	if _, err := Client(false, time.Second).Get("http://127.0.0.1:1/"); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Errorf("got %v", err)
	}
}
