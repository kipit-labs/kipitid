package config

import (
	"github.com/kipit-labs/kipitid/internal/usecase/provider"

	"fmt"
	"strings"
	"testing"
)

const secret = "0123456789abcdef0123456789abcdef"

func TestClients(t *testing.T) {
	ok := `[{"id":"kipitrek","profile":"kipit","secrets":["` + secret + `","` + secret + `x"],"redirectURIs":["https://trek.example.com/cb","http://localhost:5173/cb"],` +
		`"postLogoutRedirectURIs":["https://trek.example.com/"],"poke":"http://trek:8080/api/kipitid/poke"},` +
		`{"id":"kipitfit","secrets":["` + secret + `"],"redirectURIs":["http://127.0.0.1/cb"],"poke":"http://fit:8080/api/kipitid/poke"},` +
		`{"id":"grafana","profile":"oidc","name":"Grafana","skipConsent":true,"secrets":["` + secret + `"],"redirectURIs":["https://grafana.example.com/cb"],` +
		`"groups":["admin","editor"],"restricted":true,"mfa":true},` +
		`{"id":"photos","profile":"oidc","public":true,"redirectURIs":["com.example.photos:/cb","http://127.0.0.1/cb","https://photos.example.com/cb"]}]`
	list, err := clients(ok)
	if err != nil || len(list) != 4 || list[0].ID != "kipitrek" || len(list[0].Secrets) != 2 || list[0].Poke == "" ||
		list[0].Profile != "kipit" || list[1].Profile != "" || list[2].Profile != "oidc" ||
		list[2].Name != "Grafana" || !list[2].SkipConsent || strings.Join(list[2].Groups, ",") != "admin,editor" || !list[2].Restricted || !list[2].MFA ||
		!list[3].Public || list[2].Public {
		t.Fatalf("clients = %+v, %v", list, err)
	}
	if list, err := clients(""); err != nil || list != nil {
		t.Errorf("none = %v, %v", list, err)
	}
	client := func(id, secrets, redirects, logout string) string {
		return `[{"id":"` + id + `","secrets":[` + secrets + `],"redirectURIs":[` + redirects + `],"postLogoutRedirectURIs":[` + logout + `]}]`
	}
	s, r := `"`+secret+`"`, `"https://a.example.com/cb"`
	manyGroups := `"g0"`
	for i := range provider.MaxGroups {
		manyGroups += fmt.Sprintf(`,"g%d"`, i+1)
	}
	for name, raw := range map[string]string{
		"not JSON":                        "kipitrek",
		"an unknown field":                `[{"id":"a","secret":"` + secret + `","redirectURIs":["https://a.example.com/cb"]}]`,
		"no id":                           client("", s, r, ""),
		"an id with a colon":              client("trek:admin", s, r, ""),
		"no secret":                       client("a", "", r, ""),
		"three secrets":                   client("a", s+","+s+","+s, r, ""),
		"a short secret":                  client("a", `"short"`, r, ""),
		"no redirect":                     client("a", s, "", ""),
		"an http redirect":                client("a", s, `"http://a.example.com/cb"`, ""),
		"a relative redirect":             client("a", s, `"/cb"`, ""),
		"a fragment":                      client("a", s, `"https://a.example.com/cb#x"`, ""),
		"a custom scheme":                 client("a", s, `"trek://cb"`, ""),
		"an http logout":                  client("a", s, r, `"http://a.example.com/"`),
		"a bad poke":                      `[{"id":"a","secrets":[` + s + `],"redirectURIs":[` + r + `],"poke":"trek"}]`,
		"an unknown profile":              `[{"id":"a","profile":"admin","secrets":[` + s + `],"redirectURIs":[` + r + `]}]`,
		"an oidc client's poke":           `[{"id":"a","profile":"oidc","secrets":[` + s + `],"redirectURIs":[` + r + `],"poke":"http://a:8080/poke"}]`,
		"a kipit client skipping consent": `[{"id":"a","skipConsent":true,"secrets":[` + s + `],"redirectURIs":[` + r + `]}]`,
		"a long name":                     `[{"id":"a","profile":"oidc","name":"` + strings.Repeat("n", 81) + `","secrets":[` + s + `],"redirectURIs":[` + r + `]}]`,
		"the same id twice":               strings.TrimSuffix(client("a", s, r, ""), "]") + "," + strings.TrimPrefix(client("a", s, r, ""), "["),
		"a user in the address":           client("a", s, `"https://me@a.example.com/cb"`, ""),
		"a group with a colon":            `[{"id":"a","groups":["x:y"],"secrets":[` + s + `],"redirectURIs":[` + r + `]}]`,
		"an empty group":                  `[{"id":"a","groups":[""],"secrets":[` + s + `],"redirectURIs":[` + r + `]}]`,
		"the same group twice":            `[{"id":"a","groups":["editor","editor"],"secrets":[` + s + `],"redirectURIs":[` + r + `]}]`,
		"a public client with a secret":   `[{"id":"a","profile":"oidc","public":true,"secrets":[` + s + `],"redirectURIs":[` + r + `]}]`,
		"a public kipit client":           `[{"id":"a","profile":"kipit","public":true,"redirectURIs":[` + r + `]}]`,
		"a public client without profile": `[{"id":"a","public":true,"redirectURIs":[` + r + `]}]`,
		"a public client's http redirect": `[{"id":"a","profile":"oidc","public":true,"redirectURIs":["http://a.example.com/cb"]}]`,
		"a scheme that isn't a domain":    `[{"id":"a","profile":"oidc","public":true,"redirectURIs":["photos:/cb"]}]`,
		"a public client's fragment":      `[{"id":"a","profile":"oidc","public":true,"redirectURIs":["com.example.photos:/cb#x"]}]`,
		"a confidential app's own scheme": client("a", s, `"com.example.photos:/cb"`, ""),
		"too many groups":                 `[{"id":"a","groups":[` + manyGroups + `],"secrets":[` + s + `],"redirectURIs":[` + r + `]}]`,
	} {
		if _, err := clients(raw); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// OpenID Connect needs the key that seals its signing keys; without clients, neither is needed.
func TestLoadClients(t *testing.T) {
	t.Setenv("KIPITID_CLIENTS", `[{"id":"a","secrets":["`+secret+`"],"redirectURIs":["https://a.example.com/cb"]}]`)
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "KIPITID_SECRET_KEY") {
		t.Errorf("clients without a secret key: %v", err)
	}
	key := "AGE-SECRET-KEY-1QYPQXPQ9QCRSSZG2PVXQ6RS0ZQG3YYC5Z5TPWXQERGD3C8G7RUSQGPQYEE"
	t.Setenv("KIPITID_SECRET_KEY", " "+key+" ")
	c, err := Load()
	if err != nil || len(c.Clients) != 1 || c.SecretKey != key {
		t.Errorf("config = %+v, %v", c, err)
	}
	t.Setenv("KIPITID_CLIENTS", "[")
	if _, err := Load(); err == nil {
		t.Error("broken KIPITID_CLIENTS accepted")
	}
}
