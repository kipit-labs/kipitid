package accountshttp

import (
	"net/http"
	"slices"

	"github.com/kipit-labs/kipitid/accounts"
)

// CallbackPath is where outside providers send the browser back: the app's accounts.Options.ProviderCallback.
const CallbackPath = "/api/auth/external/callback"

// LinkPath is the home provider's link step (the client module's LinkPath).
const LinkPath = "/api/auth/oidc/link"

// needs are what a route is left out without.
type needs uint8

const (
	local needs = 1 << iota
	password
	mail
	passkey
	provider
	home
	profile
	agents
)

type route struct {
	pattern string
	// public answers signed out: a token, a pending sign-in's cookie or a credential in the request is what it checks.
	public bool
	needs  needs
}

var routes = []route{
	{"GET /api/auth/state", true, 0},
	{"POST /api/auth/setup", true, local},
	{"POST /api/auth/login", true, local | password},
	{"POST /api/auth/register", true, local},
	{"POST /api/auth/register/verify", true, local | mail}, // the link's token is the credential
	{"POST /api/auth/logout", true, 0},
	{"POST /api/auth/password/forgot", true, local | mail},
	{"POST /api/auth/password/reset", true, local | password}, // the reset token is the credential
	{"POST /api/auth/recover/options", true, local | passkey},
	{"POST /api/auth/recover", true, local | passkey}, // the reset token, the passkey and a second factor's code
	{"POST /api/invites/preview", true, local},        // the invite token is the credential
	{"POST /api/invites/accept", true, local},         // the invite token is the credential
	{"POST /api/auth/mfa", true, 0},                   // the pending sign-in's cookie and the second factor are the credentials
	{"POST /api/auth/mfa/options", true, passkey},
	{"POST /api/auth/passkey", true, local | passkey}, // the passkey is the credential
	{"POST /api/auth/passkey/options", true, local | passkey},
	{"POST /api/auth/new-account/options", true, local | passkey}, // a passkey for an account the next request makes, which checks its token
	// The provider's sign-in is the credential, the invite token for an invite.
	{"POST /api/auth/external/{id}/start", true, provider},
	{"POST /api/auth/external/{id}/invite", true, local | provider},
	{"GET " + CallbackPath, true, provider}, // the flow's cookie and the provider's code
	// The home provider's sign-in held for the link step (its cookie), and the account's password or passkey.
	{"GET " + LinkPath, true, home},
	{"POST " + LinkPath, true, home | password},
	{"POST " + LinkPath + "/passkey/options", true, home | passkey},
	{"POST " + LinkPath + "/passkey", true, home | passkey},
	{"DELETE " + LinkPath, true, home},

	{"GET /api/me", false, 0},
	{"PATCH /api/me", false, profile},
	{"DELETE /api/me", false, 0},
	{"PUT /api/me/password", false, local | password},
	{"PUT /api/me/username", false, 0},
	{"PUT /api/me/email", false, local},
	{"POST /api/me/email/confirm", false, local | mail},
	{"GET /api/me/sessions", false, 0},
	{"DELETE /api/me/sessions", false, 0},
	{"DELETE /api/me/sessions/{id}", false, 0},
	{"GET /api/me/mfa", false, 0},
	{"POST /api/me/mfa", false, 0},
	{"POST /api/me/mfa/options", false, passkey},
	{"POST /api/me/totp", false, 0},
	{"PUT /api/me/totp", false, 0},
	{"DELETE /api/me/totp", false, 0},
	{"POST /api/me/passkeys/options", false, passkey},
	{"POST /api/me/passkeys", false, passkey},
	{"PATCH /api/me/passkeys/{id}", false, passkey},
	{"DELETE /api/me/passkeys/{id}", false, passkey},
	{"POST /api/me/confirm", false, provider},
	{"GET /api/me/identities", false, provider},
	{"POST /api/me/identities", false, provider},
	{"DELETE /api/me/identities/{id}", false, provider},

	{"GET " + protectedResourcePath, true, agents},
	{"GET " + protectedResourcePath + accounts.MCPPath, true, agents},
	{"GET " + authorizationServerPath, true, agents},
	{"POST " + agentTokenPath, true, agents}, // the code and its verifier, or the refresh token, are the credential
	{accounts.MCPPath, true, agents},         // the access token is the credential
	{"POST /api/me/agents/consent", false, agents},
	{"POST /api/me/agents", false, agents},
	{"GET /api/me/agents", false, agents},
	{"DELETE /api/me/agents/{id}", false, agents},

	{"GET /api/admin/users", false, 0},
	{"DELETE /api/admin/users/{id}", false, 0},
	{"GET /api/admin/users/{id}/sessions", false, 0},
	{"DELETE /api/admin/users/{id}/sessions", false, 0},
	{"DELETE /api/admin/users/{id}/sessions/{sid}", false, 0},
	{"POST /api/admin/users/{id}/password-link", false, local},
	{"POST /api/admin/users/{id}/recovery-link", false, mail},
	{"PUT /api/admin/users/{id}/ban", false, 0},
	{"DELETE /api/admin/users/{id}/ban", false, 0},
	{"GET /api/admin/groups", false, 0},
	{"PUT /api/admin/users/{id}/groups/{group}", false, 0},
	{"DELETE /api/admin/users/{id}/groups/{group}", false, 0},
	{"GET /api/admin/invites", false, local},
	{"POST /api/admin/invites", false, local},
	{"DELETE /api/admin/invites/{id}", false, local},
	{"GET /api/admin/audit", false, 0},
}

// Routes are what Mount serves with o, as "METHOD /path" patterns. Every one under /api/admin/ is the admins', past
// a second factor (accounts.Service.AdminAccess); Public tells the ones answering signed out.
func (o Options[U]) Routes() []string {
	off := map[needs]bool{local: o.LocalOff, password: o.PasswordsOff, mail: o.MailOff, passkey: o.PasskeysOff,
		provider: o.ProvidersOff, home: o.Home == nil, profile: o.UpdateMe == nil, agents: o.Agents == nil}
	var out []string
	for _, r := range routes {
		served := true
		for n, isOff := range off {
			if isOff && r.needs&n != 0 {
				served = false
			}
		}
		if served {
			out = append(out, r.pattern)
		}
	}
	return out
}

// Public reports whether a route of Routes answers signed out; the others need a session.
func Public(pattern string) bool {
	return slices.ContainsFunc(routes, func(r route) bool { return r.public && r.pattern == pattern })
}

func (s *Server[U]) handlers() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /api/auth/state":                             s.authState,
		"POST /api/auth/setup":                            s.setup,
		"POST /api/auth/login":                            s.login,
		"POST /api/auth/register":                         s.register,
		"POST /api/auth/register/verify":                  s.verifySignUp,
		"POST /api/auth/logout":                           s.logout,
		"POST /api/auth/password/forgot":                  s.forgotPassword,
		"POST /api/auth/password/reset":                   s.resetPassword,
		"POST /api/auth/recover/options":                  s.recoverOptions,
		"POST /api/auth/recover":                          s.recoverWithPasskey,
		"POST /api/invites/preview":                       s.previewInvite,
		"POST /api/invites/accept":                        s.acceptInvite,
		"POST /api/auth/mfa":                              s.finishSignIn,
		"POST /api/auth/mfa/options":                      s.secondStepOptions,
		"POST /api/auth/passkey":                          s.passkeySignIn,
		"POST /api/auth/passkey/options":                  s.passkeySignInOptions,
		"POST /api/auth/new-account/options":              s.newAccountOptions,
		"POST /api/auth/external/{id}/start":              s.startExternal,
		"POST /api/auth/external/{id}/invite":             s.startExternalInvite,
		"GET " + CallbackPath:                             s.externalCallback,
		"GET " + LinkPath:                                 s.pendingLink,
		"POST " + LinkPath:                                s.linkHome,
		"POST " + LinkPath + "/passkey/options":           s.linkHomeOptions,
		"POST " + LinkPath + "/passkey":                   s.linkHomeWithPasskey,
		"DELETE " + LinkPath:                              s.dropLink,
		"GET /api/me":                                     s.me,
		"PATCH /api/me":                                   s.updateMe,
		"DELETE /api/me":                                  s.deleteMe,
		"PUT /api/me/password":                            s.changePassword,
		"PUT /api/me/username":                            s.setUsername,
		"PUT /api/me/email":                               s.changeEmail,
		"POST /api/me/email/confirm":                      s.confirmEmail,
		"GET /api/me/sessions":                            s.sessions,
		"DELETE /api/me/sessions":                         s.revokeOtherSessions,
		"DELETE /api/me/sessions/{id}":                    s.revokeSession,
		"GET /api/me/mfa":                                 s.mfaState,
		"POST /api/me/mfa":                                s.stepUp,
		"POST /api/me/mfa/options":                        s.stepUpOptions,
		"POST /api/me/totp":                               s.beginTOTP,
		"PUT /api/me/totp":                                s.enableTOTP,
		"DELETE /api/me/totp":                             s.disableTOTP,
		"POST /api/me/passkeys/options":                   s.passkeyOptions,
		"POST /api/me/passkeys":                           s.addPasskey,
		"PATCH /api/me/passkeys/{id}":                     s.renamePasskey,
		"DELETE /api/me/passkeys/{id}":                    s.deletePasskey,
		"POST /api/me/confirm":                            s.confirm,
		"GET /api/me/identities":                          s.identities,
		"POST /api/me/identities":                         s.link,
		"DELETE /api/me/identities/{id}":                  s.unlink,
		"GET " + protectedResourcePath:                    s.protectedResource,
		"GET " + protectedResourcePath + accounts.MCPPath: s.protectedResource,
		"GET " + authorizationServerPath:                  s.authorizationServer,
		"POST " + agentTokenPath:                          s.agentToken,
		accounts.MCPPath:                                  s.serveAgent,
		"POST /api/me/agents/consent":                     s.agentConsent,
		"POST /api/me/agents":                             s.answerAgent,
		"GET /api/me/agents":                              s.listAgents,
		"DELETE /api/me/agents/{id}":                      s.disconnectAgent,
		"GET /api/admin/users":                            s.users,
		"DELETE /api/admin/users/{id}":                    s.deleteUser,
		"GET /api/admin/users/{id}/sessions":              s.userSessions,
		"DELETE /api/admin/users/{id}/sessions":           s.revokeUserSessions,
		"DELETE /api/admin/users/{id}/sessions/{sid}":     s.revokeUserSession,
		"POST /api/admin/users/{id}/password-link":        s.passwordLink,
		"POST /api/admin/users/{id}/recovery-link":        s.recoveryLink,
		"PUT /api/admin/users/{id}/ban":                   s.ban,
		"DELETE /api/admin/users/{id}/ban":                s.unban,
		"GET /api/admin/groups":                           s.groups,
		"PUT /api/admin/users/{id}/groups/{group}":        s.addToGroup,
		"DELETE /api/admin/users/{id}/groups/{group}":     s.removeFromGroup,
		"GET /api/admin/invites":                          s.listInvites,
		"POST /api/admin/invites":                         s.createInvite,
		"DELETE /api/admin/invites/{id}":                  s.deleteInvite,
		"GET /api/admin/audit":                            s.audit,
	}
}
