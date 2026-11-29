package auth

import (
	"fmt"
	"strings"
)

// email is a message template; %s in body is where the link goes.
type email struct {
	subject, body string
}

type emailSet struct {
	passwordReset, adminReset, invite email
	// signsInWith ends a reset email to an account without a password; %s is its providers.
	signsInWith string
}

// emails holds every email kipitid sends, per language.
var emails = map[string]emailSet{
	"en": {
		passwordReset: email{"Reset your password", `Someone asked to reset the password of your kipitid account.

Choose a new password by opening this link:

%s

The link expires in 1 hour. If you did not ask for this, ignore this email; your password stays the same.
`},
		adminReset: email{"Choose a new password", `An admin of kipitid sent you a link to choose a new password:

%s

The link expires in 24 hours. Your current password works until you use it.
`},
		invite: email{"You're invited to kipitid", `You have been invited to kipitid, one account for every kipit-labs app.

Choose a password to finish creating your account:

%s

The link expires in 7 days.
`},
		signsInWith: "\nThis account has no password yet and signs in with %s: a password adds a way in, it doesn't replace it.\n",
	},
	"fr": {
		passwordReset: email{"Réinitialisez votre mot de passe", `Quelqu'un a demandé à réinitialiser le mot de passe de votre compte kipitid.

Choisissez un nouveau mot de passe en ouvrant ce lien :

%s

Le lien expire dans 1 heure. Si vous n'avez rien demandé, ignorez cet e-mail ; votre mot de passe reste le même.
`},
		adminReset: email{"Choisissez un nouveau mot de passe", `Un administrateur de kipitid vous a envoyé un lien pour choisir un nouveau mot de passe :

%s

Le lien expire dans 24 heures. Votre mot de passe actuel fonctionne jusqu'à ce que vous l'utilisiez.
`},
		invite: email{"Vous êtes invité sur kipitid", `Vous avez été invité sur kipitid, un seul compte pour toutes les applis kipit-labs.

Choisissez un mot de passe pour finir de créer votre compte :

%s

Le lien expire dans 7 jours.
`},
		signsInWith: "\nCe compte n'a pas encore de mot de passe et se connecte avec %s : un mot de passe ajoute un moyen d'entrer, il ne le remplace pas.\n",
	},
}

// emailsIn returns the emails in lang, in English when none was picked.
func emailsIn(lang string) emailSet {
	if set, ok := emails[lang]; ok {
		return set
	}
	return emails["en"]
}

// render fills in the link.
func (e email) render(link string) (subject, body string) {
	return e.subject, fmt.Sprintf(e.body, link)
}

// withProviders adds to a reset email's body the providers an account without a password signs in with, if any.
func (set emailSet) withProviders(body string, providers []string) string {
	if len(providers) == 0 {
		return body
	}
	return body + fmt.Sprintf(set.signsInWith, strings.Join(providers, ", "))
}
