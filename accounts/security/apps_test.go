package security

import (
	"encoding/base64"
	"encoding/hex"
	"testing"
)

// What each app stored with its own copy of this package, made by that code: it must open for ever.
func TestOpensWhatTheAppsStored(t *testing.T) {
	const secret, totp, password = "the hoster's secret", "JBSWY3DPEHPK3PXP", "correct horse"
	s, err := NewSecrets(secret)
	if err != nil {
		t.Fatal(err)
	}
	for app, stored := range map[string]struct{ sealed, hash string }{
		"kipitfit":   {"7WKPycscSzzA9zS9aUVusYK5aNupLGL40jWliPBYBS6CqwORFpEJMH8wZVM=", "$2a$04$xguVfXYdQtwWP2U3sdkF5Ot5QI73jjmhxeXtXWF/2g/3qycM335z6"},
		"kipitrek":   {"yemPOQNSeOB9oVl8UElP4lL/Z/0plpNE6UOIs02aoRengWkG1hByV+lvpVU=", "$2a$04$eIz6UiLEQiu0sZ/H/CpLouVJat8bzPFOuYU5v6vZzo3ZXaoAM45yq"},
		"kipitchat":  {"O6RcO3wrGTWliXpbSZCRmqICSOdQYfS4rTF78y3U/o587TP/ghwvtfQCGAQ=", "$2a$04$BWo/VsN2li8HAWWvM4PCbuu44mtBF1skwvABPcN9jVDEulUqdhygy"},
		"kipitshare": {"Dni8fHIdUsCwxb5s3yW6v6jdSWCxpK91nZxUjn7MMxq7DI4PIhD85+Yh+28=", "$2a$04$dBqgsciS8oe.orXHIFyaTOnTdlihsLAtFqwByb3u1f7RZfpdfdBxa"},
		"kipitspend": {"+LRDdLKAu5otGYQSIN2Pju3cpdDhSHwQMzzrl6GBIr1fXwA9FsEjLr7szUM=", "$2a$04$WArUSzcjWcXs0q5a3cJbrObj5SWULpHhoF9QXpsNR3qesKWgRIMAS"},
	} {
		sealed, err := base64.StdEncoding.DecodeString(stored.sealed)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := s.Open(sealed); err != nil || string(got) != totp {
			t.Errorf("%s: the sealed key opens as %q, %v", app, got, err)
		}
		if err := NewBcryptHasher(0).Compare(stored.hash, password); err != nil {
			t.Errorf("%s: the password: %v", app, err)
		}
	}
	// kipitrek's, derived; another value would forget every known device.
	if got := hex.EncodeToString(DeviceKey(secret, "kipitrek")); got != "d45431c0141fc164e25699ffca2f2dccdce88460e7fb691a07eabfacc37c95fa" {
		t.Errorf("kipitrek's device key = %s", got)
	}
	if string(DeviceKey(secret, "kipitrek")) == string(DeviceKey(secret, "kipitfit")) || string(DeviceKey("other", "kipitrek")) == string(DeviceKey(secret, "kipitrek")) {
		t.Error("two apps, or two secrets, share a device key")
	}
}
