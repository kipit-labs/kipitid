package accounts

import (
	"context"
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
	// emailChange holds the link sent to an account's new address; emailChanged tells the old one (%s: the new one).
	emailChange, emailChanged email
	// signsInWith ends a reset email to an account without a password; %s is its providers.
	signsInWith string
}

// emails holds every email the module sends, per language; render fills in {app} and {pitch}.
var emails = map[string]emailSet{
	"en": {
		passwordReset: email{"Reset your password", `Someone asked to reset the password of your {app} account.

Choose a new password by opening this link:

%s

The link expires in 1 hour. If you did not ask for this, ignore this email; your password stays the same.
`},
		adminReset: email{"Choose a new password", `An admin of {app} sent you a link to choose a new password:

%s

The link expires in 24 hours. Your current password works until you use it.
`},
		passkeyReset: email{"Add a passkey to your {app} account", `Someone asked for a way back into your {app} account.

Add a passkey on this device by opening this link:

%s

The link expires in 1 hour. If you did not ask for this, ignore this email: nothing changes.
`},
		adminPasskeyReset: email{"Add a passkey to your {app} account", `An admin of {app} sent you a link to add a passkey to your account:

%s

The link expires in 24 hours.
`},
		recoveryLink: email{"Get back into your {app} account", `An admin of {app} sent you a recovery link, for when you lost your passkeys and recovery codes:

%s

Opening it removes your account's second factors (passkeys, authenticator app, recovery codes): add a passkey or
choose a new password there. The link expires in 24 hours. If you did not ask for this, tell your admin: nothing
changes until the link is used.
`},
		invite: email{"You're invited to {app}", `You have been invited to {app}{pitch}.

Open this link to finish creating your account:

%s

The link expires in 7 days.
`},
		signUp: email{"Confirm your email for {app}", `Someone signed up to {app} with this email address.

Open this link to confirm it's yours and finish creating your account:

%s

The link expires in 24 hours. If you did not sign up, ignore this email: no account is made.
`},
		signUpTaken: email{"You already have a {app} account", `Someone tried to sign up to {app} with this email address, which already has an account.

If it was you, sign in instead. Forgot your password? Choose a new one here:

%s

If it wasn't you, ignore this email: nothing changed.
`},
		emailChange: email{"Confirm your new email for {app}", `Someone asked to use this email address for their {app} account.

If it was you, open this link, signed in to your account, to confirm the change:

%s

The link expires in 1 hour. If it wasn't you, ignore this email: nothing changes.
`},
		emailChanged: email{"Your {app} email was changed", `The email address of your {app} account is now %s.

You sign in with it from now on, and this address gets no more emails from {app}. If you did not ask for this, tell
an admin of {app} right away.
`},
		signsInWith: "\nThis account has no password yet and signs in with %s: a password adds a way in, it doesn't replace it.\n",
	},
	"fr": {
		passwordReset: email{"Réinitialisez votre mot de passe", `Quelqu'un a demandé à réinitialiser le mot de passe de votre compte {app}.

Choisissez un nouveau mot de passe en ouvrant ce lien :

%s

Le lien expire dans 1 heure. Si vous n'avez rien demandé, ignorez cet e-mail ; votre mot de passe reste le même.
`},
		adminReset: email{"Choisissez un nouveau mot de passe", `Un administrateur de {app} vous a envoyé un lien pour choisir un nouveau mot de passe :

%s

Le lien expire dans 24 heures. Votre mot de passe actuel fonctionne jusqu'à ce que vous l'utilisiez.
`},
		passkeyReset: email{"Ajoutez une clé d'accès à votre compte {app}", `Quelqu'un a demandé un moyen de revenir dans votre compte {app}.

Ouvrez ce lien là où vous voulez votre nouvelle clé d'accès :

%s

Le lien expire dans 1 heure. Si vous n'avez rien demandé, ignorez cet e-mail : rien ne change.
`},
		adminPasskeyReset: email{"Ajoutez une clé d'accès à votre compte {app}", `Un administrateur de {app} vous a envoyé un lien pour ajouter une clé d'accès à votre compte :

%s

Le lien expire dans 24 heures.
`},
		recoveryLink: email{"Retrouvez l'accès à votre compte {app}", `Un administrateur de {app} vous a envoyé un lien de récupération, pour quand vous avez perdu vos clés d'accès et vos codes de secours :

%s

L'ouvrir retire les seconds facteurs de votre compte (clés d'accès, application d'authentification, codes de
secours) : ajoutez-y une clé d'accès ou choisissez un nouveau mot de passe. Le lien expire dans 24 heures. Si vous
n'avez rien demandé, prévenez votre administrateur : rien ne change tant que le lien n'est pas utilisé.
`},
		invite: email{"Vous êtes invité sur {app}", `Vous avez été invité sur {app}{pitch}.

Ouvrez ce lien pour finir de créer votre compte :

%s

Le lien expire dans 7 jours.
`},
		signUp: email{"Confirmez votre e-mail pour {app}", `Quelqu'un s'est inscrit sur {app} avec cette adresse e-mail.

Ouvrez ce lien pour confirmer qu'elle est à vous et finir de créer votre compte :

%s

Le lien expire dans 24 heures. Si vous ne vous êtes pas inscrit, ignorez cet e-mail : aucun compte n'est créé.
`},
		signUpTaken: email{"Vous avez déjà un compte {app}", `Quelqu'un a essayé de s'inscrire sur {app} avec cette adresse e-mail, qui a déjà un compte.

Si c'était vous, connectez-vous plutôt. Mot de passe oublié ? Choisissez-en un nouveau ici :

%s

Si ce n'était pas vous, ignorez cet e-mail : rien n'a changé.
`},
		emailChange: email{"Confirmez votre nouvel e-mail pour {app}", `Quelqu'un a demandé à utiliser cette adresse e-mail pour son compte {app}.

Si c'est vous, ouvrez ce lien en étant connecté à votre compte pour confirmer le changement :

%s

Le lien expire dans 1 heure. Si ce n'est pas vous, ignorez cet e-mail : rien ne change.
`},
		emailChanged: email{"Votre e-mail {app} a changé", `L'adresse e-mail de votre compte {app} est maintenant %s.

C'est avec elle que vous vous connectez désormais, et {app} n'écrira plus à cette adresse-ci. Si vous n'avez rien
demandé, prévenez tout de suite un administrateur de {app}.
`},
		signsInWith: "\nCe compte n'a pas encore de mot de passe et se connecte avec %s : un mot de passe ajoute un moyen d'entrer, il ne le remplace pas.\n",
	},
}

// emailsIn returns the emails in the first language of lang there are emails in: an account's "fr", a browser's "fr-CA"
// or its whole Accept-Language, which lists the preferred first. In English when there is none.
func emailsIn(lang string) emailSet {
	for lang != "" {
		var tag string
		tag, lang, _ = strings.Cut(lang, ",")
		tag, _, _ = strings.Cut(tag, ";")
		tag, _, _ = strings.Cut(strings.TrimSpace(tag), "-")
		if set, ok := emails[strings.ToLower(tag)]; ok {
			return set
		}
	}
	return emails["en"]
}

// render fills in the app's name, the invite's pitch and the link (the body's %s). The app's text is never a format:
// a "100% Fit" stays as written.
func (e email) render(name, pitch, link string) (subject, body string) {
	fill := strings.NewReplacer("{app}", name, "{pitch}", pitch).Replace
	before, after, _ := strings.Cut(e.body, "%s")
	return fill(e.subject), fill(before) + link + fill(after)
}

// withProviders adds to a reset email's body the providers an account without a password signs in with, if any.
func (set emailSet) withProviders(body string, providers []string) string {
	if len(providers) == 0 {
		return body
	}
	return body + fmt.Sprintf(set.signsInWith, strings.Join(providers, ", "))
}

// brand is the name the emails give the app: the instance's (Options.Brand), else the app's.
func (s *Service[U]) brand(ctx context.Context) string {
	if s.opts.Brand != nil {
		if b := s.opts.Brand(ctx); b != "" {
			return b
		}
	}
	return s.opts.Name
}
