package client

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"time"
)

// LinkPath is where an app serves the link step: a sign-in whose email is an account's of the app, made before the
// provider, waits there for the person to prove the account is theirs (its password). An unverified email proves
// nothing, so the app never links by email alone.
const LinkPath = "/api/auth/oidc/link"

// The held sign-in stays in the app's memory, found by a cookie of the browser it came back to, so a link only
// works in that browser, and only for a few minutes.
const (
	linkCookie = "kipitid_link"
	linkTTL    = 5 * time.Minute
	// maxLinks caps the sign-ins held at once, the oldest dropped first, so a flood of sign-ins can't grow the store
	// without end. shortcut: a flood past it drops real people's sign-ins (they sign in again); a shared store with
	// per-IP caps if that happens.
	maxLinks = 10_000
)

type heldLink struct {
	key     string
	id      Identity
	expires time.Time
	// claimed while a request checks the password: one at a time.
	claimed bool
}

// HoldLink keeps id, the provider's sign-in, for 5 minutes, tied to this browser by a cookie: the app calls it
// instead of starting a session when id's email is an existing account's, then shows its link step. It replaces the
// browser's earlier one.
// shortcut: held in memory, so one app replica; a shared store if apps run several.
func (c *Client) HoldLink(w http.ResponseWriter, r *http.Request, id Identity) {
	token := random()
	now := c.now()
	c.linkMu.Lock()
	if old, ok := c.linkKey(r); ok {
		c.forget(old)
	}
	// Oldest first: expired ones, then as many as the cap needs, without looking at the rest.
	for e := c.order.Front(); e != nil && (!now.Before(e.Value.(*heldLink).expires) || c.order.Len() >= c.maxLinks); e = c.order.Front() {
		c.forget(e.Value.(*heldLink).key)
	}
	key := hashLink(token)
	c.links[key] = c.order.PushBack(&heldLink{key: key, id: id, expires: now.Add(linkTTL)})
	c.linkMu.Unlock()
	c.setLinkCookie(w, token, int(linkTTL.Seconds()))
}

// PendingLink is the browser's held sign-in, without using it: what the link step shows (the email).
func (c *Client) PendingLink(r *http.Request) (Identity, bool) {
	c.linkMu.Lock()
	defer c.linkMu.Unlock()
	h, _, ok := c.held(r)
	if !ok {
		return Identity{}, false
	}
	return h.id, true
}

// ClaimLink hands the browser's held sign-in to one request at a time: until release, other claims get false, so a
// link happens once. release(true) ends it (linked, or the person chose not to); release(false) gives it back for
// another try (a wrong password), until it expires.
func (c *Client) ClaimLink(r *http.Request) (id Identity, release func(done bool), ok bool) {
	c.linkMu.Lock()
	defer c.linkMu.Unlock()
	h, key, ok := c.held(r)
	if !ok || h.claimed {
		return Identity{}, nil, false
	}
	h.claimed = true
	return h.id, func(done bool) {
		c.linkMu.Lock()
		defer c.linkMu.Unlock()
		if done || !c.now().Before(h.expires) {
			if e, ok := c.links[key]; ok && e.Value == h {
				c.forget(key)
			}
			return
		}
		h.claimed = false
	}, true
}

// DropLink ends the browser's held sign-in, if any, and clears its cookie.
func (c *Client) DropLink(w http.ResponseWriter, r *http.Request) {
	c.linkMu.Lock()
	if key, ok := c.linkKey(r); ok {
		c.forget(key)
	}
	c.linkMu.Unlock()
	c.setLinkCookie(w, "", -1)
}

// held finds the browser's unexpired held sign-in; c.linkMu is held.
func (c *Client) held(r *http.Request) (*heldLink, string, bool) {
	key, ok := c.linkKey(r)
	if !ok {
		return nil, "", false
	}
	e, ok := c.links[key]
	if !ok || !c.now().Before(e.Value.(*heldLink).expires) {
		return nil, "", false
	}
	return e.Value.(*heldLink), key, true
}

// forget drops the held sign-in at key, if any; c.linkMu is held.
func (c *Client) forget(key string) {
	if e, ok := c.links[key]; ok {
		c.order.Remove(e)
		delete(c.links, key)
	}
}

// linkKey is the store's key for the browser's cookie: its hash, so the store holds no usable token.
func (c *Client) linkKey(r *http.Request) (string, bool) {
	name, _ := c.linkCookie()
	ck, err := r.Cookie(name)
	if err != nil || ck.Value == "" {
		return "", false
	}
	return hashLink(ck.Value), true
}

func hashLink(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// linkCookie is __Host- with secure cookies (on /, as the prefix needs), so a sibling subdomain can't plant one.
func (c *Client) linkCookie() (name, path string) {
	if c.cfg.SecureCookies {
		return "__Host-" + linkCookie, "/"
	}
	return linkCookie, LinkPath
}

func (c *Client) setLinkCookie(w http.ResponseWriter, value string, maxAge int) {
	name, path := c.linkCookie()
	// Lax: it is set on the provider's redirect back, a top-level GET from its site.
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: path, MaxAge: maxAge, HttpOnly: true,
		Secure: c.cfg.SecureCookies, SameSite: http.SameSiteLaxMode})
}
