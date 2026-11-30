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
	// recoveryLink is an admin's link for whoever lost every second factor.
	recoveryLink email
	// passkeyReset and adminPasskeyReset replace the reset emails with passwords off: the link adds a passkey.
	passkeyReset, adminPasskeyReset email
	// signUp holds a sign-up's link; signUpTaken answers a sign-up with an address that has an account (%s: the
	// forgotten password page).
	signUp, signUpTaken email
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
		passkeyReset: email{"Add a passkey to your kipitid account", `Someone asked for a way back into your kipitid account.

Add a passkey on this device by opening this link:

%s

The link expires in 1 hour. If you did not ask for this, ignore this email: nothing changes.
`},
		adminPasskeyReset: email{"Add a passkey to your kipitid account", `An admin of kipitid sent you a link to add a passkey to your account:

%s

The link expires in 24 hours.
`},
		recoveryLink: email{"Get back into your kipitid account", `An admin of kipitid sent you a recovery link, for when you lost your passkeys and recovery codes:

%s

Opening it removes your account's second factors (passkeys, authenticator app, recovery codes): add a passkey or
choose a new password there. The link expires in 24 hours. If you did not ask for this, tell your admin: nothing
changes until the link is used.
`},
		invite: email{"You're invited to kipitid", `You have been invited to kipitid, one account for every kipit-labs app.

Open this link to finish creating your account:

%s

The link expires in 7 days.
`},
		signUp: email{"Confirm your email for kipitid", `Someone signed up to kipitid with this email address.

Open this link to confirm it's yours and finish creating your account:

%s

The link expires in 24 hours. If you did not sign up, ignore this email: no account is made.
`},
		signUpTaken: email{"You already have a kipitid account", `Someone tried to sign up to kipitid with this email address, which already has an account.

If it was you, sign in instead. Forgot your password? Choose a new one here:

%s

If it wasn't you, ignore this email: nothing changed.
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
		passkeyReset: email{"Ajoutez une clé d'accès à votre compte kipitid", `Quelqu'un a demandé un moyen de revenir dans votre compte kipitid.

Ouvrez ce lien là où vous voulez votre nouvelle clé d'accès :

%s

Le lien expire dans 1 heure. Si vous n'avez rien demandé, ignorez cet e-mail : rien ne change.
`},
		adminPasskeyReset: email{"Ajoutez une clé d'accès à votre compte kipitid", `Un administrateur de kipitid vous a envoyé un lien pour ajouter une clé d'accès à votre compte :

%s

Le lien expire dans 24 heures.
`},
		recoveryLink: email{"Retrouvez l'accès à votre compte kipitid", `Un administrateur de kipitid vous a envoyé un lien de récupération, pour quand vous avez perdu vos clés d'accès et vos codes de secours :

%s

L'ouvrir retire les seconds facteurs de votre compte (clés d'accès, application d'authentification, codes de
secours) : ajoutez-y une clé d'accès ou choisissez un nouveau mot de passe. Le lien expire dans 24 heures. Si vous
n'avez rien demandé, prévenez votre administrateur : rien ne change tant que le lien n'est pas utilisé.
`},
		invite: email{"Vous êtes invité sur kipitid", `Vous avez été invité sur kipitid, un seul compte pour toutes les applis kipit-labs.

Ouvrez ce lien pour finir de créer votre compte :

%s

Le lien expire dans 7 jours.
`},
		signUp: email{"Confirmez votre e-mail pour kipitid", `Quelqu'un s'est inscrit sur kipitid avec cette adresse e-mail.

Ouvrez ce lien pour confirmer qu'elle est à vous et finir de créer votre compte :

%s

Le lien expire dans 24 heures. Si vous ne vous êtes pas inscrit, ignorez cet e-mail : aucun compte n'est créé.
`},
		signUpTaken: email{"Vous avez déjà un compte kipitid", `Quelqu'un a essayé de s'inscrire sur kipitid avec cette adresse e-mail, qui a déjà un compte.

Si c'était vous, connectez-vous plutôt. Mot de passe oublié ? Choisissez-en un nouveau ici :

%s

Si ce n'était pas vous, ignorez cet e-mail : rien n'a changé.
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

// render fills in the instance's name (in place of kipitid's) and the link.
func (e email) render(name, link string) (subject, body string) {
	return strings.ReplaceAll(e.subject, DefaultBrandName, name), fmt.Sprintf(strings.ReplaceAll(e.body, DefaultBrandName, name), link)
}

// withProviders adds to a reset email's body the providers an account without a password signs in with, if any.
func (set emailSet) withProviders(body string, providers []string) string {
	if len(providers) == 0 {
		return body
	}
	return body + fmt.Sprintf(set.signsInWith, strings.Join(providers, ", "))
}
