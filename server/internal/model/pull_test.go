package model

import "testing"

func TestPullURL(t *testing.T) {
	for _, c := range []struct {
		ip, endpoint, want string // want "" = reddedilir
	}{
		{"10.0.0.5", "/api/v1/status", "https://10.0.0.5:9443/api/v1/status"},
		{"192.168.1.5", "/s?x=1", "https://192.168.1.5:9443/s?x=1"},
		{"2001:db8::5", "/s", "https://[2001:db8::5]:9443/s"},
		{"127.0.0.1", "/s", "https://127.0.0.1:9443/s"}, // server ile aynı makinedeki agent
		{"10.0.0.5", "//other.example/s", "https://10.0.0.5:9443//other.example/s"},
		{"10.0.0.5", "@other.example/s", ""},
		{"10.0.0.5", "s", ""},
		{"10.0.0.5", "", ""},
		{"10.0.0.5", ".other.example/s", ""},
		{"10.0.0.5", "/a\nb", ""},
		{"10.0.0.5", "/a#b", ""},
		{"169.254.169.254", "/s", ""},
		{"::ffff:169.254.169.254", "/s", ""},
		{"fe80::1", "/s", ""},
		{"224.0.0.1", "/s", ""},
		{"0.0.0.0", "/s", ""},
		{"::", "/s", ""},
		{"host.example", "/s", ""},
	} {
		got, err := PullURL(c.ip, 9443, c.endpoint)
		if got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("PullURL(%q, %q) = %q, %v; want %q", c.ip, c.endpoint, got, err, c.want)
		}
	}
}
