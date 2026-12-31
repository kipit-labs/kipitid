# @kipit-labs/accounts

The account UI on the `accountshttp` routes: the signed-out pages, the account page, the admin's members, invites
and audit log, as React components and TanStack Query hooks, with an `en`/`fr` catalog. kipitid's own UI is built on
it. No router: the app routes, and hands the package its `navigate` and its paths.

```sh
pnpm add @kipit-labs/accounts @kipit-labs/kipitidy @tanstack/react-query i18next react-i18next sonner
```

```css
/* after tailwindcss and kipitidy's theme */
@import "@kipit-labs/accounts/accounts.css";
```

```tsx
import { AccountsProvider, accountsNamespace, accountsResources } from "@kipit-labs/accounts";

for (const [lng, bundle] of Object.entries(accountsResources)) i18n.addResourceBundle(lng, accountsNamespace, bundle);

<AccountsProvider
  appName="kipitfit" // {{app}} in the strings: "Welcome back to kipitfit."
  logo={<Logo />} // over the signed-out pages' card; the name alone without
  navigate={(href, o) => navigate(href, o)} // react-router's: links change page without a reload
  paths={{ forgotPassword: "/forgot", audit: (email) => `/admin/audit?${new URLSearchParams(email ? { email } : {})}` }} // where they aren't the defaults
  fetcher={(url, init) => api(url, init)} // optional: the app's request function, throwing its own error class
  home={{ name: "kipitid", start: "/api/auth/oidc/start", account: "https://id.example.com/" }} // the home provider
  providers={false} // accountshttp.Options.ProvidersOff: no linked providers
  usernames={false} // accounts.Options.Usernames off
  agentScopes={{ read: t("agents.read"), write: t("agents.write") }} // accountshttp.Options.Agents: what each scope lets an AI agent do
  onLanguage={(lng) => setLanguage(lng)} // the language picked on the account page, once saved
  picture={(u) => u.picture && `/api/social/people/${u.id}/picture?v=${u.picture}`} // where an account's picture is, for the account page and the admin's people; without it, the generated avatar
  afterSignIn={() => null} // optional: a page to load once signed in, instead of staying in the app
>
```

**What the app provides**: a `QueryClientProvider` around it, i18next with the package's bundle added, kipitidy's
`TooltipProvider` and its `Toaster` mounted (errors and confirmations are sonner toasts), a route per page below, and
the server's `accountshttp` routes under `/api`. `paths` defaults to `/` (sign-in, and `home`,
where a sign-in, a sign-up and the setup land), `/register` and `/forgot-password`; without `audit`,
a member's sheet has no link to the audit log.

**What the server says** comes from `GET /api/auth/state`, read once under `["auth"]`:

- what it turned off (`localOff`, `passwordsOff`, `emailEnabled`, `passkeys`, `registrationOpen`, `providers`), left
  out of the pages: no form when the home provider is the only way in (`SignIn` goes straight there, unless the
  sign-in there just failed, came back still signed out, or the person signed out or deleted their account in the
  last 30 seconds: then it shows its button; an app signs out with `useSignOut` for that), no password when passwords
  are off, an admin link to copy when there is no mail. A signed-out page the server turned off (`Setup` once set up,
  `Register` while sign-up is closed, `VerifyEmail` too, the others when only the home provider signs in) shows
  `Unavailable` instead of its form: "Not available here", with the home provider's sign-in when there is one.
- `atProvider`: the account signs in at the home provider alone, so the account page links to its account there
  instead of a password and second factors (the `atProvider` prop overrides it). Its deletion says leaving the app
  (`account.leave*`: "Leave {{app}}", its account at the home provider stays), as the module's apps do: their
  `Repo.DeleteUser` takes such an account off the app only. To say what goes, reword `account.leaveDescription` and
  `account.leaveConfirmHome`.
- `atKipitid`: that home provider is kipitid (`accounts.Options.Kipitid`), which keeps the account's name, language and
  friends for every app. So `ProfileSection` shows the name and language with a link to `home.account`, instead of
  fields the app would refuse to save, and leaving the app says they stay (`account.leaveKeepsKipitid`, after your
  own `leave*` texts: don't repeat it there). `useAtKipitid` says it for the app's own fields kipitid keeps.
- `adminAccess`: why this admin's session can't act as admin yet, as `AdminAccess` says. `AdminGate` follows it:
  `mfa_setup_required` adds a second factor, `step_up_required` confirms it's them, `reauth_required` and
  `provider_mfa_required` give a button to `home.start?prompt=login`, back to the page.

| Export | What |
|---|---|
| `SignIn`, `SecondStep` `{methods}`, `Setup`, `Register`, `VerifyEmail`, `AcceptInvite`, `ForgotPassword`, `ResetPassword` | the signed-out pages, one per route of the app's; `ResetPassword` also adds a passkey from a recovery link, and asks an account with no email for one |
| `ConfirmEmail` | the page of the link mailed to an account's new address, at `/confirm-email`, for the signed in and the signed out alike: it shows the sign-in first when there is none |
| `LinkAccount` | the link step: the home provider signed in someone with the email of an account made here (`link_required`); they link it with its password or one of its passkeys (`GET /api/auth/oidc/link` says whether it has one), or cancel. The page the app's callback sends a held sign-in to (the client module's `HoldLink`) |
| `Unavailable` | the signed-out pages' "not available here", for the app's own |
| `NewRecoveryCodes` | the recovery codes a sign-in's new passkey brought, over the page, before the sign-in goes on: mount it once |
| `AccountPage` `{before?, profile?, aside?, children?, usernameWarning?}` | the account page, one row per setting, changed in a dialog: profile, username, email, password, passkeys, authenticator app and recovery codes, linked providers, sessions, connected AI agents (with `agentScopes`), deletion |
| `ProfileSection`, `UsernameSection`, `EmailSection`, `PasswordSection`, `SecondFactors`, `Passkeys`, `AuthenticatorApp`, `RecoveryCodes`, `LinkedProviders`, `Sessions`, `Agents`, `DeleteAccount`, `AtProvider`, `StepUp`, `HomeSignInAgain` | its sections, for a page of the app's own |
| `ConnectAgent` | the page at `/connect-agent`, signed in, where an AI agent asks to connect (an app with an MCP server): signed out, show the sign-in there, which comes back |
| `AdminGate` | the admin pages' gate, as the state's `adminAccess` says, or as an admin request refused |
| `Members` | the admin's people in groups, admins, members and banned (search, who is pending, ban, admin and groups, password and recovery links, where they are signed in with a way to sign them out of one device or everywhere, deleting their account, details; for someone the home provider signs in, only what applies to this app) with the invites nobody used yet and the dialog that makes one; it takes `details={(user) => …}`, what the app adds to someone's details |
| `AuditLog` `{search, kinds?}` | the admin's audit log, newest first, with its filters. `search` is the page's query string from the app's router (`<AuditLog search={useLocation().search} />`), which holds the filters: point `paths.audit` at it. `kinds` names the kinds the app logs itself (`accounts.Options.AuditKinds`): `{kind, category, label, alarming?}`. Behind `AdminGate`, as the others |
| `Shell`, `Form`, `ProofForm`, `ProviderButtons`, `OrDivider`, `Switch`, `PasswordInput`, `UsernameInput`, `Setting`, `ListState` | the pieces, for the app's own signed-out pages and settings |
| `useAuthState`, `useAtProvider`, `useAtKipitid`, `useMe`, `useSetMe`, `useUpdateMe`, `useSignOut` (on to the home provider's sign-out when the server answers a `redirect`), `useMFA`, `useIdentities`, `useStepUp`, `useApi`, `useFormat`, `useErrorMessage`, `useErrorToast` | the hooks behind them; `accountsKeys` for invalidating |
| `ApiError`, `isHttpError`, `codeOf`, `noteStepUp`, `noteSignedOut`, `describeUserAgent`, `isAdmin` | helpers for the app's global error handler, so its own requests do what the package's do |
| `Account`, `State`, `Invite`, `SessionView`, `MFAState`, … and every `Code*` | the JSON and error codes, generated from `accounts/wire.go` and `accountshttp/wire.go` |

**The slots**: the app's own account fields go in `AccountPage`'s slots: `profile` under name and language (a
`Setting` row per field, saved with `useUpdateMe` to the app's `UpdateMe` hook), `aside` under the ways to sign in,
`children` above the deletion, `before` over the title; `usernameWarning` is a text under the username. `useMe<User>()` and
`useUpdateMe<User>()` take the app's user type:

```tsx
function Units() {
  const me = useMe<User>();
  const update = useUpdateMe<User>(useErrorToast()(t("saveFailed")));
  return (
    <Setting label={t("unit")}>
      <Segmented value={me.unit} onValueChange={(unit) => update.mutate({ unit })}>…</Segmented>
    </Setting>
  );
}

<AccountPage profile={<Units />} aside={<Strava />} />
```

The page is made of kipitidy's `SettingsGroup` and `SettingRow`: a slot built with them looks like the rest. Any other
child of `profile` gets a row's padding and line. A section placed on a page of the app's own is a card by itself.

**Strings** are in the `accounts` namespace (`accountsNamespace`); to reword one, add the same key there after the
package's bundle (`addResourceBundle(lng, accountsNamespace, mine, true, true)`). An error shows the app's
`errors.<code>` (default namespace) when it has one, else the package's, else the server's message.

**Requests**: `fetcher` gets the full URL (`/api/...`); without it, the package fetches with the session cookie and
throws its `ApiError`. Either way it reads a failed request by its `status`, `code` and `params`. Its queries use the
keys `["auth"]`, `["mfa"]`, `["identities"]`, `["sessions"]`, `["agents"]` and `["admin", ...]`. Its mutations show their own toasts
(`meta: { error: false }` for an app whose cache shows them). Without the app's help, the package handles two
answers itself:

- **Signed out**: a 401 or `signed_out` (the session expired, or the second step waited too long) refetches
  `["auth"]`, so the app, which shows its sign-in when the state has no user, falls back to it. `noteSignedOut(qc, err)`
  does the same for the app's own requests.
- **Confirm it's you**: `step_up_required`, `confirm_required`, `reauth_required` or `provider_mfa_required` sets
  `["stepUp"]`, so `AdminGate` asks for it. `noteStepUp(qc, err)` does the same for the app's own admin pages.

Peers: kipitidy 0.24 or later (`SettingsGroup`, `SettingRow`), React 19, TanStack Query 5, i18next 26 and react-i18next 17, sonner 2.

Development, in `web/accounts/`: `pnpm install`, then `pnpm typecheck`, `pnpm lint`, `pnpm test`, `pnpm build`.
`pnpm types` regenerates `src/types.gen.ts` and `src/http.gen.ts` from the Go structs (tygo); CI fails when they are
stale (`pnpm types:check`).

Releases: a PR titled `chore(release): accounts-ui X.Y.Z` bumping `version` in `web/accounts/package.json`; merging it
tags `accounts-ui/vX.Y.Z`, publishes to npm and creates the GitHub release (`.github/workflows/release-accounts-ui.yml`).
The first version is published by hand: until then, the workflow tags nothing.

Part of [kipitid](https://github.com/kipit-labs/kipitid): the routes and the rules behind this UI are the Go module
`github.com/kipit-labs/kipitid/accounts`.
