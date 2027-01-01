package provider

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/ids"
)

// Passes: a kipit app asking another for something as a person signed in to it. An admin says which app may call which,
// to read, to write too, or all the person could do there; none may to start with. The caller names the person and the kipitid session they signed in
// from (sid), and gets a token for that one app, which lasts minutes.

// PassTTL is how long a pass lasts: what a taken one is worth, and how long a sign-out or a ban takes to reach it.
const PassTTL = 5 * time.Minute

var (
	ErrCall = domain.Coded(domain.ErrInvalid, "invalid_call", "one kipit app may call another, not itself, to none, read, write or full")
	// ErrCallRefused is also the answer about an app that doesn't exist: the caller learns nothing of the others.
	ErrCallRefused = domain.Coded(domain.ErrForbidden, "call_refused", "an admin of kipitid hasn't let this app do that in the other one")
	// ErrSessionOver is a session signed out, expired or someone else's, or its person banned or deleted.
	ErrSessionOver  = domain.Coded(domain.ErrForbidden, "session_over", "the kipitid session the person signed in from is over: they must sign in again")
	ErrPassNoAccess = domain.Coded(domain.ErrForbidden, "no_access", "this person may not use that app")
	ErrPassMFA      = domain.Coded(domain.ErrForbidden, "mfa_required", "that app takes only sign-ins that passed a second factor")
)

// CallAccess is what an app may do at another.
type CallAccess string

const (
	CallNone  CallAccess = "none"
	CallRead  CallAccess = "read"
	CallWrite CallAccess = "write" // and read
	CallFull  CallAccess = "full"  // and write, on every route of the app but the account's and the admin's
)

// AppCall is an app another one may call.
type AppCall struct {
	App   string `json:"app"`
	Write bool   `json:"write"`
	Full  bool   `json:"full"`
}

// SetCall lets the kipit app caller call the kipit app callee, or no longer. Any two, KIPITID_CLIENTS' too.
func (s *Service) SetCall(ctx context.Context, me domain.User, caller, callee string, access CallAccess) error {
	if !me.IsAdmin() {
		return domain.ErrNotAdmin
	}
	for _, id := range []string{caller, callee} {
		c, err := s.Client(ctx, id)
		if errors.Is(err, ErrUnknownClient) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		if !ProfileOf(c).API {
			return ErrCall
		}
	}
	if caller == callee || !slices.Contains([]CallAccess{CallNone, CallRead, CallWrite, CallFull}, access) {
		return ErrCall
	}
	was, err := s.call(ctx, caller, callee)
	if err != nil || was == access {
		return err
	}
	if access == CallNone {
		err = s.repos.DeleteAppCall(ctx, caller, callee)
	} else {
		err = s.repos.SetAppCall(ctx, domain.AppCall{Caller: caller, Callee: callee,
			Write: access == CallWrite || access == CallFull, Full: access == CallFull})
	}
	if err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditClientUpdated, Actor: me.Email, Detail: fmt.Sprintf("%s: calls %s %s", caller, callee, access)})
	return nil
}

// call is what caller may do at callee.
func (s *Service) call(ctx context.Context, caller, callee string) (CallAccess, error) {
	calls, err := s.repos.ListAppCalls(ctx)
	i := slices.IndexFunc(calls, func(c domain.AppCall) bool { return c.Caller == caller && c.Callee == callee })
	switch {
	case err != nil || i < 0:
		return CallNone, err
	case calls[i].Full:
		return CallFull, nil
	case calls[i].Write:
		return CallWrite, nil
	}
	return CallRead, nil
}

// CallableApp is an app the caller may call, at URL.
type CallableApp struct {
	ID, Name, URL string
	Write, Full   bool
}

// Callable are the apps caller may call.
func (s *Service) Callable(ctx context.Context, caller string) ([]CallableApp, error) {
	calls, err := s.repos.ListAppCalls(ctx)
	if err != nil {
		return nil, err
	}
	var out []CallableApp
	for _, call := range calls {
		if call.Caller != caller {
			continue
		}
		c, err := s.callee(ctx, call.Callee)
		if errors.Is(err, ErrCallRefused) { // gone from KIPITID_CLIENTS, or no kipit app any more
			continue
		} else if err != nil {
			return nil, err
		}
		out = append(out, CallableApp{ID: c.ID, Name: c.DisplayName(), URL: appURL(c), Write: call.Write, Full: call.Full})
	}
	return out, nil
}

// callee is the kipit app id, at an address known; ErrCallRefused otherwise.
func (s *Service) callee(ctx context.Context, id string) (domain.OIDCClient, error) {
	c, err := s.Client(ctx, id)
	if errors.Is(err, ErrUnknownClient) || err == nil && (!ProfileOf(c).API || appURL(c) == "") {
		return domain.OIDCClient{}, ErrCallRefused
	}
	return c, err
}

// appURL is where the kipit app c is served: every one takes its sign-ins at the same path. "" when c says otherwise.
func appURL(c domain.OIDCClient) string {
	for _, uri := range c.RedirectURIs {
		if base, ok := strings.CutSuffix(uri, appRedirect); ok {
			return base
		}
	}
	return ""
}

// PassRequest is caller asking to act in App as Subject, signed in to it from their kipitid session SessionID.
type PassRequest struct {
	Caller, Subject, SessionID, App string
	Write, Full                     bool
}

// Pass is what a pass says; the API signs it.
type Pass struct {
	ID, Caller, Subject, App string
	Write, Full              bool
	URL                      string
	IssuedAt, ExpiresAt      time.Time
	// SessionID, Email, Name and Username are for a Full one only: the app may have to make the person's account from it.
	SessionID, Email, Name, Username string
}

// NewPass checks all of r now: that an admin let the caller do it, that the person's session is live, and that they may
// sign in to both apps, as if they did.
func (s *Service) NewPass(ctx context.Context, r PassRequest) (Pass, error) {
	access, err := s.call(ctx, r.Caller, r.App)
	if err != nil {
		return Pass{}, err
	}
	if access == CallNone || r.Write && access == CallRead || r.Full && access != CallFull {
		return Pass{}, ErrCallRefused
	}
	callee, err := s.callee(ctx, r.App)
	if err != nil {
		return Pass{}, err
	}
	caller, err := s.Client(ctx, r.Caller)
	if err != nil {
		return Pass{}, err
	}
	sess, err := s.repos.GetSessionByID(ctx, r.SessionID)
	if domain.IsKind(err, domain.ErrNotFound) || err == nil && sess.UserID != r.Subject {
		return Pass{}, ErrSessionOver
	} else if err != nil {
		return Pass{}, err
	}
	u, err := s.repos.GetUser(ctx, r.Subject)
	if domain.IsKind(err, domain.ErrNotFound) || err == nil && u.BannedAt != nil {
		return Pass{}, ErrSessionOver
	} else if err != nil {
		return Pass{}, err
	}
	if !caller.Allows(u.Groups) || !callee.Allows(u.Groups) {
		return Pass{}, ErrPassNoAccess
	}
	if callee.MFA && !slices.Contains(Methods(sess), "mfa") {
		return Pass{}, ErrPassMFA
	}
	now := s.now()
	p := Pass{ID: ids.New(), Caller: caller.ID, Subject: u.ID, App: callee.ID, Write: r.Write || r.Full, Full: r.Full,
		URL: appURL(callee), IssuedAt: now, ExpiresAt: now.Add(PassTTL)}
	if r.Full {
		p.SessionID, p.Email, p.Name, p.Username = sess.ID, u.Email, u.Name, u.Username
	}
	return p, nil
}
