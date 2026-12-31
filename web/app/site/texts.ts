/** The page's words. Not in the app's catalogs: the app would ship them. */
const en = {
  title: "kipitid: one sign-in for all your apps",
  description:
    "One account for the apps you host: sign in once with a passkey, keep the same friends everywhere, and choose who gets into what. An OpenID Connect provider you run yourself.",
  nav: "Language and links",
  start: "Get started",
  demo: "Try the demo",
  sourceOnGitHub: "Source code on GitHub",
  hero: {
    title: "Sign in once, for all your apps.",
    text: "kipitid keeps the accounts of the apps you host. Your people sign in once, and every app knows who they are.",
    alt: "Nora's badge, signed in with a passkey. Beside it, five apps, kipitrek, kipitfit, kipitchat, kipitspend and kipitshare, each show her as signed in.",
    with: "Signed in with a passkey",
    in: "Signed in",
  },
  friends: {
    title: "Add a friend once",
    text: "Friends belong to the account, not to one app. The same person is there to tag on a hike in kipitrek, to follow in kipitfit and to message in kipitchat.",
    profile: "Change your name and the kipit apps show the new one. Hikes, workouts and messages stay in their own app: kipitid never holds them.",
    alt: "Nora's friends, Sam and Elif, both shown in kipitrek, kipitfit and kipitchat. Tomás has asked to be her friend.",
    heading: "Friends",
    asks: "Wants to be your friend",
    accept: "Accept",
  },
  apps: {
    title: "It opens other doors too",
    text: "kipitid speaks OpenID Connect, so it signs people in to apps that aren't ours. The docs have the settings for Immich, Jellyfin, Forgejo and Grafana.",
    groups: "Before the first sign-in, people see what the app would know, and can refuse. Keep an app for some groups, and nobody else gets in.",
    alt: "The screen before signing in to Immich: it would know who Nora is, her name and language, and her email address. She can allow it or not.",
    ask: "Sign in to Immich?",
    back: "You'll go back to photos.example.com.",
    knows: ["Who you are on kipitid, to recognise you", "Your name and language", "Your email address"],
    allow: "Allow",
    deny: "Don't allow",
  },
  safe: {
    title: "Harder to get in, unless it's you",
    text: "Sign in with a passkey, or a password and an authenticator app, with recovery codes for the bad days. Admins can't do without a second factor.",
    log: "Repeated wrong passwords lock the guesser out, not the owner on a device they already use. Every sign-in, failure and change is in the audit log.",
    alt: "The audit log: Nora signs in with a passkey, someone fails to sign in as Sam and is locked out, then Sam signs in and adds a passkey.",
    heading: "Audit log",
    events: [
      { time: "18:42", who: "Nora", what: "Signed in with a passkey" },
      { time: "18:20", who: "Sam", what: "Passkey added" },
      { time: "18:19", who: "Sam", what: "Signed in with an authenticator code" },
      { time: "17:56", who: "Sam", what: "Sign-in locked for this network", bad: true },
      { time: "17:55", who: "Sam", what: "Wrong password, 5 times", bad: true },
    ],
  },
  details: {
    title: "Also on the key ring",
    list: [
      ["By invitation", "An admin's link lets one person in, once. Or open sign-up to everyone."],
      ["Other ways in", "Let people come with Google, Microsoft, Authentik, Keycloak or another OpenID Connect provider."],
      ["Your name on the door", "Put your own name, logo and colours on the sign-in page. It checks that the text stays readable."],
      ["No passwords at all", "One setting makes the server passkey-only. A lost passkey is replaced from a link by email."],
      ["Out everywhere", "See the browsers you're signed in on and end any of them, in the kipit apps too."],
      ["Only if you want it", "Each kipit app also runs alone, with its own accounts. Link them to kipitid later."],
    ],
  },
  closing: { title: "One key for the whole house.", text: "kipitid is open source and runs on your own server, in one Docker container." },
};

const fr: typeof en = {
  title: "kipitid : une seule connexion pour toutes vos applis",
  description:
    "Un seul compte pour les applis que vous hébergez : connectez-vous une fois avec une clé d'accès, gardez les mêmes amis partout et choisissez qui accède à quoi. Un fournisseur OpenID Connect sur votre serveur.",
  nav: "Langue et liens",
  start: "Installer",
  demo: "Essayer la démo",
  sourceOnGitHub: "Code source sur GitHub",
  hero: {
    title: "Une seule connexion pour toutes vos applis.",
    text: "kipitid garde les comptes des applis que vous hébergez. Chacun se connecte une fois, et toutes les applis le reconnaissent.",
    alt: "Le badge de Nora, connectée avec une clé d'accès. À côté, cinq applis, kipitrek, kipitfit, kipitchat, kipitspend et kipitshare, l'affichent toutes comme connectée.",
    with: "Connectée avec une clé d'accès",
    in: "Connectée",
  },
  friends: {
    title: "Un ami s'ajoute une seule fois",
    text: "Les amis sont liés au compte, pas à une appli. La même personne se retrouve sur une rando dans kipitrek, dans le fil de kipitfit et dans les messages de kipitchat.",
    profile: "Changez de nom, et les applis kipit affichent le nouveau. Randos, séances et messages restent dans leur appli : kipitid ne les a jamais.",
    alt: "Les amis de Nora, Sam et Elif, présents dans kipitrek, kipitfit et kipitchat. Tomás lui a envoyé une demande d'ami.",
    heading: "Amis",
    asks: "Souhaite devenir votre ami",
    accept: "Accepter",
  },
  apps: {
    title: "Il ouvre aussi d'autres portes",
    text: "kipitid parle OpenID Connect : il connecte aussi à des applis qui ne sont pas les nôtres. La documentation donne les réglages pour Immich, Jellyfin, Forgejo et Grafana.",
    groups: "Avant la première connexion, chacun voit ce que l'appli saurait et peut refuser. Réservez une appli à certains groupes, et personne d'autre n'entre.",
    alt: "L'écran avant de se connecter à Immich : l'appli saurait qui est Nora, son nom et sa langue, et son adresse e-mail. Elle peut autoriser ou non.",
    ask: "Se connecter à Immich ?",
    back: "Vous serez renvoyé vers photos.example.com.",
    knows: ["Qui vous êtes sur kipitid, pour vous reconnaître", "Votre nom et votre langue", "Votre adresse e-mail"],
    allow: "Autoriser",
    deny: "Ne pas autoriser",
  },
  safe: {
    title: "Difficile d'entrer, sauf pour vous",
    text: "Connectez-vous avec une clé d'accès, ou un mot de passe et une appli d'authentification, avec des codes de secours pour les mauvais jours. Pour les admins, le second facteur est obligatoire.",
    log: "Trop de mots de passe erronés bloquent celui qui devine, pas le propriétaire sur un appareil qu'il utilise déjà. Connexions, échecs et changements : tout est dans le journal d'audit.",
    alt: "Le journal d'audit : Nora se connecte avec une clé d'accès, quelqu'un échoue à se connecter au compte de Sam et se retrouve bloqué, puis Sam se connecte et ajoute une clé d'accès.",
    heading: "Journal d'audit",
    events: [
      { time: "18:42", who: "Nora", what: "Connexion avec une clé d'accès" },
      { time: "18:20", who: "Sam", what: "Clé d'accès ajoutée" },
      { time: "18:19", who: "Sam", what: "Connexion avec un code d'authentification" },
      { time: "17:56", who: "Sam", what: "Connexion bloquée pour ce réseau", bad: true },
      { time: "17:55", who: "Sam", what: "Mot de passe erroné, 5 fois", bad: true },
    ],
  },
  details: {
    title: "Aussi sur le trousseau",
    list: [
      ["Sur invitation", "Le lien d'un admin fait entrer une personne, une fois. Ou ouvrez les inscriptions à tous."],
      ["D'autres entrées", "Laissez venir avec Google, Microsoft, Authentik, Keycloak ou un autre fournisseur OpenID Connect."],
      ["Votre nom sur la porte", "Mettez votre nom, votre logo et vos couleurs sur la page de connexion. Il vérifie que le texte reste lisible."],
      ["Sans aucun mot de passe", "Un réglage suffit pour n'accepter que les clés d'accès. Une clé perdue se remplace depuis un lien par e-mail."],
      ["Déconnecté partout", "Voyez les navigateurs où vous êtes connecté et fermez-en un, jusque dans les applis kipit."],
      ["Seulement si vous voulez", "Chaque appli kipit fonctionne aussi seule, avec ses propres comptes. Reliez-les à kipitid plus tard."],
    ],
  },
  closing: { title: "Une clé pour toute la maison.", text: "kipitid est libre et tourne sur votre propre serveur, dans un seul conteneur Docker." },
};

export const texts = { en, fr };
export type Lang = keyof typeof texts;
export type Texts = typeof en;
