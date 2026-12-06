package provider

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
)

const provisionKey = "a-provision-secret-of-at-least-32-chars"

func chatRequest() ProvisionRequest {
	return ProvisionRequest{Profile: "kipit", ClientID: "kipitchat", Name: "kipitchat", AppURL: "https://chat.example.com"}
}

func provisioning(t *testing.T) (*Service, *fakeRepos) {
	t.Helper()
	s, repos, _ := newService(t)
	s.SetProvisionSecret(provisionKey)
	return s, repos
}

func lastAudit(t *testing.T, repos *fakeRepos, kind domain.AuditKind, detail string) {
	t.Helper()
	if ev := repos.audit[len(repos.audit)-1]; ev.Kind != kind || ev.Actor != "provisioner" || ev.Detail != detail {
		t.Errorf("audit %+v, want %s %q", ev, kind, detail)
	}
}

// A kipit app is provisioned from its URL alone: every other URL is the same in each kipit app. The world turns on,
// the app can call /api/v1, a taken ID gets the next one, and deleting it is logged and turns the world off.
func TestProvisionKipit(t *testing.T) {
	s, repos := provisioning(t)
	s.envWorld = false // a kipitid with no kipit app yet

	id, sec, err := s.Provision(ctx, provisionKey, chatRequest())
	if err != nil || id != "kipitchat" || len(sec) < 32 {
		t.Fatalf("provision = %q, %q, %v", id, sec, err)
	}
	c := repos.clients["kipitchat"]
	if c.Profile != "kipit" || !c.Provisioned || c.Name != "kipitchat" || c.Poke != "https://chat.example.com/api/kipitid/poke" ||
		!slices.Equal(c.RedirectURIs, []string{"https://chat.example.com/api/auth/oidc/callback"}) ||
		!slices.Equal(c.PostLogoutRedirectURIs, []string{"https://chat.example.com/"}) || slices.Contains(c.SecretHashes, sec) || c.CreatedAt.IsZero() {
		t.Errorf("client %+v", c)
	}
	if err := s.CheckApp(ctx, "kipitchat", sec); err != nil {
		t.Errorf("its secret on /api/v1: %v", err)
	}
	if !s.World() {
		t.Error("World is off with a kipit app provisioned")
	}
	lastAudit(t, repos, domain.AuditClientCreated, "kipitchat: provisioned for chat.example.com")

	if a, err := s.ProvisionedClient(ctx, provisionKey, "kipitchat"); err != nil || !a.Provisioned || a.Secrets != 1 || a.Profile != "kipit" {
		t.Errorf("get = %+v, %v", a, err)
	}
	if a, err := s.AdminClients(ctx, admin); err != nil || !slices.ContainsFunc(a, func(c AdminClient) bool { return c.ID == "kipitchat" && c.Provisioned }) {
		t.Errorf("the panel's apps = %+v, %v", a, err)
	}

	if id, _, err := s.Provision(ctx, provisionKey, chatRequest()); err != nil || id != "kipitchat-2" {
		t.Errorf("a second one = %q, %v", id, err)
	}
	for _, id := range []string{"kipitchat", "kipitchat-2"} {
		if err := s.Unprovision(ctx, provisionKey, id); err != nil {
			t.Fatal(err)
		}
	}
	lastAudit(t, repos, domain.AuditClientDeleted, "kipitchat-2: provisioned for chat.example.com")
	if len(repos.clients) != 0 || s.World() {
		t.Errorf("after deleting: %+v, World = %v", repos.clients, s.World())
	}
	if err := s.Unprovision(ctx, provisionKey, "kipitchat"); err != nil {
		t.Errorf("deleting it again = %v", err)
	}
	_, err = s.ProvisionedClient(ctx, provisionKey, "kipitchat")
	isErr(t, "get one gone", err, domain.ErrNotFound)
}

// Any OpenID Connect app may be provisioned with its redirect URIs: sign-in only, no poke, the world unchanged.
func TestProvisionOIDC(t *testing.T) {
	s, repos := provisioning(t)
	s.envWorld = false
	req := ProvisionRequest{Profile: "oidc", ClientID: "vault", RedirectURIs: vault.RedirectURIs, PostLogoutRedirectURIs: []string{"https://vault.example.com/"}}
	id, _, err := s.Provision(ctx, provisionKey, req)
	if c := repos.clients[id]; err != nil || c.Profile != "oidc" || c.Poke != "" || !c.Provisioned || !slices.Equal(c.RedirectURIs, vault.RedirectURIs) {
		t.Errorf("provision = %+v, %v", c, err)
	}
	if s.World() {
		t.Error("World on with an oidc app")
	}
}

// Off, the API isn't there; a wrong or missing secret is refused and logged, before anything else is checked.
func TestProvisionSecret(t *testing.T) {
	s, repos, _ := newService(t)
	_, _, err := s.Provision(ctx, "", chatRequest())
	isErr(t, "off", err, domain.ErrNotFound)

	s.SetProvisionSecret(provisionKey)
	for _, key := range []string{"", "wrong", provisionKey + "x", strings.ToUpper(provisionKey)} {
		_, _, err := s.Provision(ctx, key, ProvisionRequest{})
		isErr(t, "provision with "+key, err, ErrProvisionRefused)
		_, err = s.ProvisionedClient(ctx, key, "trek")
		isErr(t, "get with "+key, err, ErrProvisionRefused)
		isErr(t, "delete with "+key, s.Unprovision(ctx, key, "trek"), ErrProvisionRefused)
	}
	if ev := repos.audit[len(repos.audit)-1]; ev.Kind != domain.AuditProvisionRefused || ev.Actor != "provisioner" {
		t.Errorf("audit %+v", ev)
	}
	if len(repos.clients) != 0 {
		t.Errorf("clients made: %+v", repos.clients)
	}
}

// Requests describing no valid client are refused.
func TestProvisionRequests(t *testing.T) {
	s, _ := provisioning(t)
	for name, c := range map[string]struct {
		edit func(*ProvisionRequest)
		want error
	}{
		"http":            {func(r *ProvisionRequest) { r.AppURL = "http://chat.example.com" }, ErrAppURL},
		"a path":          {func(r *ProvisionRequest) { r.AppURL = "https://chat.example.com/evil" }, ErrAppURL},
		"a query":         {func(r *ProvisionRequest) { r.AppURL = "https://chat.example.com?x=1" }, ErrAppURL},
		"a user":          {func(r *ProvisionRequest) { r.AppURL = "https://me@chat.example.com" }, ErrAppURL},
		"no host":         {func(r *ProvisionRequest) { r.AppURL = "https://" }, ErrAppURL},
		"no profile":      {func(r *ProvisionRequest) { r.Profile = "" }, ErrProvisionRequest},
		"a bad client ID": {func(r *ProvisionRequest) { r.ClientID = "Kipit Chat" }, ErrProvisionRequest},
		"no client ID":    {func(r *ProvisionRequest) { r.ClientID = "" }, ErrProvisionRequest},
		"a long name":     {func(r *ProvisionRequest) { r.Name = strings.Repeat("n", 81) }, ErrClientNameLong},
		"oidc, no URI":    {func(r *ProvisionRequest) { r.Profile = "oidc" }, ErrProvisionRequest},
		"oidc, a bad URI": {func(r *ProvisionRequest) { r.Profile, r.RedirectURIs = "oidc", []string{"ftp://x"} }, nil},
	} {
		r := chatRequest()
		c.edit(&r)
		_, _, err := s.Provision(ctx, provisionKey, r)
		if c.want == nil {
			if err == nil {
				t.Errorf("%s: no error", name)
			}
			continue
		}
		isErr(t, name, err, c.want)
	}
	// localhost may be http, as redirect URIs: an app tried on a laptop.
	local := chatRequest()
	local.AppURL = "http://localhost:8080/"
	if _, _, err := s.Provision(ctx, provisionKey, local); err != nil {
		t.Errorf("localhost: %v", err)
	}
}

// It deletes only what it made: an app set in KIPITID_CLIENTS or made in the panel stays. KIPITID_CLIENTS' apps are
// taken IDs too.
func TestProvisionOthersApps(t *testing.T) {
	s, repos := provisioning(t)
	if _, _, err := s.CreateClient(ctx, admin, "vault", vault); err != nil {
		t.Fatal(err)
	}
	isErr(t, "a panel app", s.Unprovision(ctx, provisionKey, "vault"), ErrNotProvisioned)
	isErr(t, "an env app", s.Unprovision(ctx, provisionKey, "trek"), ErrNotProvisioned)
	if _, ok := repos.clients["vault"]; !ok {
		t.Error("the panel app was deleted")
	}
	if a, err := s.ProvisionedClient(ctx, provisionKey, "trek"); err != nil || !a.Env || a.Provisioned {
		t.Errorf("get an env app = %+v, %v", a, err)
	}
	req := chatRequest()
	req.ClientID = "trek"
	if id, _, err := s.Provision(ctx, provisionKey, req); err != nil || id != "trek-2" {
		t.Errorf("an env app's ID = %q, %v", id, err)
	}
	// Every ID up to id-20 taken.
	for n := 1; n <= maxFreeID; n++ {
		id := "kipitchat"
		if n > 1 {
			id = fmt.Sprintf("kipitchat-%d", n)
		}
		repos.clients[id] = domain.OIDCClient{ID: id}
	}
	_, _, err := s.Provision(ctx, provisionKey, chatRequest())
	isErr(t, "every ID taken", err, ErrClientTaken)
}

// A failing store fails the call and makes or deletes nothing; an app made between the free-ID check and the write
// wins.
func TestProvisionStorageFails(t *testing.T) {
	s, repos := provisioning(t)
	for _, method := range []string{"GetClient", "CreateClient"} {
		repos.fail = map[string]bool{method: true}
		_, _, err := s.Provision(ctx, provisionKey, chatRequest())
		isErr(t, "provision, "+method+" down", err, errStorage)
	}
	repos.fail = nil
	id, _, err := s.Provision(ctx, provisionKey, chatRequest())
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"GetClient", "DeleteClient"} {
		repos.fail = map[string]bool{method: true}
		isErr(t, "delete, "+method+" down", s.Unprovision(ctx, provisionKey, id), errStorage)
	}
	repos.fail = map[string]bool{"GetClient": true}
	_, err = s.ProvisionedClient(ctx, provisionKey, id)
	isErr(t, "get, store down", err, errStorage)
	repos.fail = nil
	if _, ok := repos.clients[id]; !ok {
		t.Error("deleted with the store down")
	}

	race := &raceRepos{fakeRepos: repos}
	s.repos = race
	_, _, err = s.Provision(ctx, provisionKey, ProvisionRequest{Profile: "oidc", ClientID: "late", RedirectURIs: vault.RedirectURIs})
	isErr(t, "an ID taken meanwhile", err, ErrClientTaken)
}

// raceRepos makes the client being created just before the write, as another admin would.
type raceRepos struct{ *fakeRepos }

func (r *raceRepos) CreateClient(_ context.Context, c domain.OIDCClient) error {
	r.clients[c.ID] = domain.OIDCClient{ID: c.ID}
	return domain.ErrConflict
}

// A kipit app keeps the kipit rules in the panel: its poke URL can be changed, an oidc app gets none.
func TestPanelPoke(t *testing.T) {
	s, _ := provisioning(t)
	id, _, err := s.Provision(ctx, provisionKey, chatRequest())
	if err != nil {
		t.Fatal(err)
	}
	set := ClientSettings{Name: "kipitchat", RedirectURIs: []string{"https://chat.example.com/api/auth/oidc/callback"}, Poke: "http://chat:8080/api/kipitid/poke"}
	if c, err := s.UpdateClient(ctx, admin, id, set); err != nil || c.Poke != set.Poke || c.Profile != "kipit" || !c.Provisioned {
		t.Errorf("update = %+v, %v", c, err)
	}
	set.Poke = "ftp://chat"
	_, err = s.UpdateClient(ctx, admin, id, set)
	isErr(t, "an ftp poke", err, ErrPoke)
	_, _, err = s.CreateClient(ctx, admin, "vault", ClientSettings{RedirectURIs: vault.RedirectURIs, Poke: "https://vault.example.com/poke"})
	isErr(t, "an oidc app's poke", err, ErrPoke)
}

// The tool says who may sign in when it makes a client and later, for its own only, and picks from the shared groups.
func TestProvisionAccess(t *testing.T) {
	s, repos := provisioning(t)
	if err := s.CreateSharedGroup(ctx, admin, "family"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ProvisionGroups(ctx, provisionKey); err != nil || !slices.Equal(got, []string{"family"}) {
		t.Errorf("groups = %v, %v", got, err)
	}
	req := chatRequest()
	req.Access = Access{Restricted: true, AllowedGroups: []string{"nope"}}
	_, _, err := s.Provision(ctx, provisionKey, req)
	isErr(t, "a group that isn't there", err, ErrUnknownShared)
	req.AllowedGroups = []string{"family"}
	if _, _, err := s.Provision(ctx, provisionKey, req); err != nil {
		t.Fatal(err)
	}
	if c := repos.clients["kipitchat"]; !c.Restricted || !slices.Equal(c.AllowedGroups, []string{"family"}) {
		t.Errorf("client %+v", c)
	}
	c, err := s.SetProvisionedAccess(ctx, provisionKey, "kipitchat", Access{})
	if err != nil || c.Restricted || len(c.AllowedGroups) != 0 || c.Poke == "" {
		t.Errorf("open to everyone = %+v, %v", c, err)
	}
	lastAudit(t, repos, domain.AuditClientUpdated, "kipitchat: allowedGroups, restricted off")

	if _, _, err := s.CreateClient(ctx, admin, "wiki", ClientSettings{RedirectURIs: []string{"https://wiki.example.com/cb"}}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]error{"wiki": ErrNotProvisioned, trek.ID: ErrNotProvisioned, "gone": domain.ErrNotFound} {
		_, err := s.SetProvisionedAccess(ctx, provisionKey, id, Access{Restricted: true})
		isErr(t, "the access of "+id, err, want)
	}
	_, err = s.SetProvisionedAccess(ctx, "wrong", "kipitchat", Access{})
	isErr(t, "a wrong secret", err, ErrProvisionRefused)
	_, err = s.ProvisionGroups(ctx, "wrong")
	isErr(t, "the groups, a wrong secret", err, ErrProvisionRefused)
}
