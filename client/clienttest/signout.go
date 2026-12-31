package clienttest

import "github.com/kipit-labs/kipitid/client"

// SignOutEverywhere ends subject's sessions at kipitid now (user.sessions_revoked): the app ends theirs made before.
func (k *Kipitid) SignOutEverywhere(subject string) { k.SignOut(subject, "") }

// SignOut ends subject's kipitid session sid now, as signing out of one browser does: a user.sessions_revoked naming
// it, so the app ends only the sessions signed in from it (User.SID). A snapshot says only when.
func (k *Kipitid) SignOut(subject, sid string) {
	k.apiMu.Lock()
	defer k.apiMu.Unlock()
	k.over[sid] = sid != ""
	if u, ok := k.users[subject]; ok {
		at := k.now()
		u.SessionsRevokedAt = &at
		k.users[subject] = u
		k.event(client.EventSessionsRevoked, subject, "")
		k.events[len(k.events)-1].SID = sid
	}
}
