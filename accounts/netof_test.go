package accounts

import "testing"

func TestNetOf(t *testing.T) {
	for ip, want := range map[string]string{
		"192.0.2.1":            "192.0.2.1",
		"::ffff:192.0.2.1":     "192.0.2.1",
		"2001:db8:1:2::1":      "2001:db8:1:2::/64",
		"2001:db8:1:2:ffff::9": "2001:db8:1:2::/64",
		"":                     "",
		"junk":                 "junk",
	} {
		if got := NetOf(ip); got != want {
			t.Errorf("NetOf(%q) = %q, want %q", ip, got, want)
		}
	}
}
