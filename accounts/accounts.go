// Package accounts holds the rules of accounts: the first admin, sign-up by invite or open registration, password
// sign-in, sessions, password resets and changes, email verification, bans, admins, account deletion, passkeys, second
// factors (TOTP, recovery codes) and the security events they write. Storage stays in the app, behind Repo; hashing,
// mail, WebAuthn and sealing are ports it fills (Options). The app's user type embeds Account.
package accounts

import (
	"cmp"
	"context"
	"errors"
	"net/netip"
	"slices"
	"time"
)

// GroupAdmin is the group of the admins. Apps with no other groups store it alone.
const GroupAdmin = "admin"

func (a Account) IsAdmin() bool { return slices.Contains(a.Groups, GroupAdmin) }

// SignInKinds are the audit events where an account signs in: a sign-in, and the setup, sign-up, invite or password
// reset that signs it in. A changed email counts too: the log goes by email, and the new one would have none.
var SignInKinds = []AuditKind{AuditSignIn, AuditSetup, AuditRegistered, AuditInviteAccepted, AuditPasswordReset, AuditEmailChanged}

// SignUp is a sign-up waiting for its email to be verified: the account is made from it when the link is opened.
type SignUp struct {
	TokenHash    string
	Email        string
	Name         string
	Username     string
	PasswordHash string
	CreatedAt    time.Time
	ExpiresAt    time.Time
}

// PasswordReset is a link to choose a new password; an account has at most one.
type PasswordReset struct {
	TokenHash string
	UserID    string
	CreatedAt time.Time
	ExpiresAt time.Time
	// Recovery is a link that removes the account's second factors, for whoever lost them all.
	Recovery bool
}

// AMR is the amr value (RFC 8176) a sign-in with p adds.
func (p Passkey) AMR() string {
	if p.Synced {
		return "swk"
	}
	return "hwk"
}

// NetOf is the network failures from ip count against: an IPv4 address itself, or an IPv6 address's /64, which one
// subscriber usually holds whole and can pick any address in.
func NetOf(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	if a = a.Unmap(); a.Is4() {
		return a.String()
	}
	p, _ := a.Prefix(64)
	return p.String()
}

// Client is who makes a request, recorded on the sessions it starts and the events it causes.
type Client struct {
	UserAgent string
	IP        string
}

type clientKey struct{}

// WithClient attaches the requesting client to ctx: the app's HTTP layer does it for every request.
func WithClient(ctx context.Context, c Client) context.Context {
	return context.WithValue(ctx, clientKey{}, c)
}

// ErrNoClient is a sign-in without WithClient on its context: the per-network lock would count every network's
// failures as one, and let anyone lock any account. A programmer error, answered as an internal one.
var ErrNoClient = errors.New("accounts: no client on the context: call WithClient with the request's IP")

// wayIn is why a local way in, or a check of its token, can't go on: local login off, or no client.
func (s *Service[U]) wayIn(ctx context.Context) error {
	return cmp.Or(s.localOff(), needClient(ctx))
}

// needClient is ErrNoClient without the request's client: every way in and every check of a token needs it.
func needClient(ctx context.Context) error {
	_, err := clientNet(ctx)
	return err
}

// clientNet is the network the request comes from (NetOf), or ErrNoClient.
func clientNet(ctx context.Context) (string, error) {
	c, ok := ctx.Value(clientKey{}).(Client)
	if !ok || c.IP == "" {
		return "", ErrNoClient
	}
	return NetOf(c.IP), nil
}

// ClientFrom returns the client attached by WithClient, or a zero Client.
func ClientFrom(ctx context.Context) Client {
	c, _ := ctx.Value(clientKey{}).(Client)
	return c
}
