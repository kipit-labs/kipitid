package client

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// A sign-in's state, nonce and PKCE verifier live in a cookie of the browser that started it, so a link carrying
// someone else's code signs no one in, and the app keeps nothing between the two steps.
const (
	flowCookie = "kipitid_flow"
	flowTTL    = 10 * time.Minute
)

type flow struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	// Next is the app's page to land on once signed in.
	Next string `json:"r"`
}

// Start sends the browser to the provider to sign in; ?next= is the app's page to come back to, and ?prompt=login
// asks for a fresh sign-in even when the provider has a session (Identity.AuthTime then says when).
func (c *Client) Start(w http.ResponseWriter, r *http.Request) {
	p, err := c.provider(r.Context())
	if err != nil {
		c.app.Failed(w, r, err)
		return
	}
	f := flow{State: random(), Nonce: random(), Verifier: oauth2.GenerateVerifier(), Next: localPath(r.URL.Query().Get("next"))}
	raw, _ := json.Marshal(f)
	c.setCookie(w, base64.RawURLEncoding.EncodeToString(raw), int(flowTTL.Seconds()))
	opts := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(f.Verifier), oidc.Nonce(f.Nonce)}
	if r.URL.Query().Get("prompt") == "login" {
		opts = append(opts, oauth2.SetAuthURLParam("prompt", "login"))
	}
	http.Redirect(w, r, c.oauth(p).AuthCodeURL(f.State, opts...), http.StatusFound)
}

// Callback is where the provider sends the browser back: it checks the response, redeems the code, verifies the
// ID token and hands the identity to the app's SignIn.
func (c *Client) Callback(w http.ResponseWriter, r *http.Request) {
	f, ok := c.readFlow(r)
	c.setCookie(w, "", -1) // a sign-in is used once
	id, err := c.finish(r, f, ok)
	if err == nil {
		err = c.app.SignIn(w, r, id)
	}
	if err != nil {
		c.app.Failed(w, r, err)
		return
	}
	http.Redirect(w, r, f.Next, http.StatusFound)
}

func (c *Client) finish(r *http.Request, f flow, ok bool) (Identity, error) {
	q := r.URL.Query()
	if !ok || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(f.State)) != 1 {
		return Identity{}, ErrExpired
	}
	p, err := c.provider(r.Context())
	if err != nil {
		return Identity{}, err
	}
	// RFC 9207: a response from another provider (mix-up) names its own issuer, or none.
	if iss := q.Get("iss"); iss != c.cfg.Issuer && (iss != "" || p.issParam) {
		return Identity{}, refused("the response names issuer %q", iss)
	}
	if e := q.Get("error"); e != "" {
		return Identity{}, refused("%s: %s", e, q.Get("error_description"))
	}
	ctx := c.ctx(r.Context())
	tok, err := c.oauth(p).Exchange(ctx, q.Get("code"), oauth2.VerifierOption(f.Verifier))
	if err != nil {
		return Identity{}, refused("code exchange: %v", err)
	}
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		return Identity{}, refused("no ID token")
	}
	idt, err := p.oidc.Verifier(&oidc.Config{ClientID: c.cfg.ClientID}).Verify(ctx, raw)
	if err != nil {
		return Identity{}, refused("ID token: %v", err)
	}
	if subtle.ConstantTimeCompare([]byte(idt.Nonce), []byte(f.Nonce)) != 1 {
		return Identity{}, refused("the ID token is for another sign-in")
	}
	var claims struct {
		Email         string   `json:"email"`
		EmailVerified bool     `json:"email_verified"`
		Name          string   `json:"name"`
		Username      string   `json:"preferred_username"`
		Groups        []string `json:"groups"`
		AuthTime      int64    `json:"auth_time"`
		SID           string   `json:"sid"`
		AMR           []string `json:"amr"`
	}
	if err := idt.Claims(&claims); err != nil {
		return Identity{}, refused("ID token claims: %v", err)
	}
	id := Identity{Subject: idt.Subject, Email: claims.Email, EmailVerified: claims.EmailVerified, Name: claims.Name,
		Username: claims.Username, Admin: admin(claims.Groups, c.cfg.ClientID), IDToken: raw, SID: claims.SID,
		MFA: slices.Contains(claims.AMR, "mfa")}
	if claims.AuthTime > 0 {
		id.AuthTime = time.Unix(claims.AuthTime, 0)
	}
	return id, nil
}

// cookie names the sign-in's cookie and its path. With secure cookies it is __Host-, which needs Path=/: a sibling
// subdomain can't plant one with a state of its own.
func (c *Client) cookie() (name, path string) {
	if c.cfg.SecureCookies {
		return "__Host-" + flowCookie, "/"
	}
	return flowCookie, CallbackPath
}

func (c *Client) setCookie(w http.ResponseWriter, value string, maxAge int) {
	name, path := c.cookie()
	// Lax: the provider sends the browser back with a top-level GET from its own site.
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: path, MaxAge: maxAge, HttpOnly: true,
		Secure: c.cfg.SecureCookies, SameSite: http.SameSiteLaxMode})
}

func (c *Client) readFlow(r *http.Request) (flow, bool) {
	var f flow
	name, _ := c.cookie()
	ck, err := r.Cookie(name)
	if err != nil {
		return f, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(ck.Value)
	if err != nil || json.Unmarshal(raw, &f) != nil || f.State == "" {
		return flow{}, false
	}
	f.Next = localPath(f.Next)
	return f, true
}

func random() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b) // never fails (crypto/rand panics on failure since Go 1.24)
	return base64.RawURLEncoding.EncodeToString(b)
}

// localPath keeps p if it is a path on the app's host, so a sign-in can't be made to land elsewhere. Browsers read
// a backslash as a slash and drop tabs and newlines, so /\x and /<tab>/x would go to host x: none of them passes.
func localPath(p string) string {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") ||
		strings.ContainsFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f || r == '\\' }) {
		return "/"
	}
	return p
}
