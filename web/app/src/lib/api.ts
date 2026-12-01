import type { Visibility } from "@kipit-labs/social";

import type { CreationOptions, RequestOptions } from "./webauthn";

export class ApiError extends Error {
  readonly status: number;
  /** Names the error for the UI, which shows errors.<code> in its language. */
  readonly code?: string;
  /** Values the message for code is built from, e.g. a length limit. */
  readonly params?: Record<string, string | number>;

  constructor(status: number, message: string, code?: string, params?: Record<string, string | number>) {
    super(message);
    this.status = status;
    this.code = code;
    this.params = params;
  }
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  // A file (a logo) goes as it is, with its own type.
  if (typeof init.body === "string") headers.set("Content-Type", "application/json");
  const res = await fetch(`/api${path}`, { ...init, headers, credentials: "same-origin" });
  if (!res.ok) {
    let body: { error?: string; code?: string; params?: Record<string, string | number> } = {};
    try {
      body = await res.json();
    } catch {
      // Non-JSON error body.
    }
    throw new ApiError(res.status, body.error ?? res.statusText, body.code, body.params);
  }
  return res.status === 204 ? (undefined as T) : ((await res.json()) as T);
}

const send = <T>(method: string, path: string, body?: unknown) =>
  request<T>(path, { method, body: body === undefined ? undefined : JSON.stringify(body) });

export type Unit = "kg" | "lb";

export type User = {
  id: string;
  email: string;
  name: string;
  /** The name the apps know them by (preferred_username), lower case; absent until picked. */
  username?: string;
  /** "admin" is an admin of kipitid and every app. */
  groups: string[];
  /** "" until the user picks one. */
  language: "" | "en" | "fr";
  unit: Unit;
  visibility: Visibility;
  bannedAt?: string;
  banReason?: string;
  /** Has a second factor: an authenticator app or a passkey. */
  mfa: boolean;
  createdAt: string;
  /** In the admin's list only: the last sign-in, absent if never. */
  lastSignInAt?: string;
};

export const isAdmin = (u: Pick<User, "groups">) => u.groups.includes("admin");

/** A second factor a sign-in may ask for. */
export type Method = "totp" | "recovery" | "passkey";

/** A right password on an account with a second factor: the sign-in waits for one of methods. */
export type SecondStep = { mfa: Method[] };

/** What a sign-in answers: the user (with the recovery codes a passkey just made brought), or the second step it
 * waits for. */
export type SignedIn = (User & { recoveryCodes?: string[] }) | SecondStep;

/** A passkey made for an account the request makes (newAccountPasskey). */
export type NewPasskeyFields = { ceremony?: string; passkeyName?: string; credential?: unknown };

/** registrationOpen: anyone may sign up; emailEnabled: the server sends reset links itself; passkeys: it takes
 * passkeys; mfa: the second step a sign-in from this browser waits for. */
/** The instance's name, its light and dark accents (#rrggbb) and its logo's hash; kipitid's own where unset. */
export type Radius = "none" | "small" | "medium" | "large" | "full";
export type Font = "geist" | "system" | "serif" | "mono";
export type Density = "comfortable" | "compact";
/** The instance's look: each field unset is kipitid's own. */
export type Theme = { accent?: string; accentDark?: string; tint?: string; radius?: Radius; font?: Font; density?: Density };
export type Branding = Theme & { name?: string; logo?: string };

export type AuthState = {
  setupRequired: boolean;
  registrationOpen: boolean;
  emailEnabled: boolean;
  passkeys?: boolean;
  /** Passkey-only: no password signs in or is asked for. */
  passwordsOff?: boolean;
  /** Whether kipit apps share this kipitid: unit and visibility mean something only then. */
  world?: boolean;
  mfa?: Method[];
  /** The external providers to sign in with. */
  providers?: ProviderButton[];
  branding?: Branding;
  user?: User;
};

export type ProviderButton = { id: string; name: string };

/** What a provider's sign-in does for someone no account is linked to: refuse them, or make them an account. */
export type ExternalPolicy = "link" | "create";

export type ExternalProvider = {
  id: string;
  name: string;
  issuer: string;
  clientId: string;
  policy: ExternalPolicy;
  /** The email domains create is limited to; none is any. */
  domains: string[] | null;
  /** Sign-in through it is turned off; its identities stay linked. */
  signInOff: boolean;
  createdAt: string;
};

export type ProviderInput = Omit<ExternalProvider, "id" | "createdAt" | "domains" | "signInOff"> & { clientSecret: string; domains: string[] };

/** An app signing in through kipitid, as the admin panel shows it: never a secret. Env ones (KIPITID_CLIENTS) are read-only. */
export type AdminApp = AppSettings & {
  id: string;
  profile: "kipit" | "oidc";
  /** No secret: PKCE is its proof. */
  public: boolean;
  env: boolean;
  /** How many secrets work: two during a rotation. */
  secrets: number;
  createdAt?: string;
};
/** What an admin sets of an app made in the panel. */
export type AppSettings = {
  name: string;
  redirectURIs: string[];
  postLogoutRedirectURIs: string[];
  groups: string[];
  skipConsent: boolean;
  mfa: boolean;
  restricted: boolean;
};

/** An identity at a provider linked to the account; provider is its name, or its issuer once removed. */
export type LinkedIdentity = {
  id: string;
  issuer: string;
  provider: string;
  /** Its provider's id; none once the provider is removed. */
  providerId?: string;
  email: string;
  createdAt: string;
  lastUsedAt?: string;
};

/** password: the account has one, which changes to how it signs in ask for. */
export type Identities = { password: boolean; identities: LinkedIdentity[] };

/** The provider's page to send the browser to. */
export type ExternalStart = { url: string };

/** A passkey ceremony the server started: options go to the browser, ceremony comes back with its answer. */
export type Ceremony<O> = { ceremony: string; options: O };

/** A second factor: a code (authenticator app or recovery code) or a passkey's answer. */
export type Proof = { code?: string; ceremony?: string; credential?: unknown };

/** synced: kept by a password manager or a cloud keychain, rather than one device. */
export type Passkey = { id: string; name: string; synced: boolean; createdAt: string; lastUsedAt?: string };

export type MFAState = { totp: boolean; recoveryCodes: number; passkeys: Passkey[] };

/** A signed-in browser. */
export type Session = { id: string; userAgent: string; ip: string; createdAt: string; lastUsedAt: string; current: boolean };

export type Invite = { id: string; email: string; createdBy: string; createdAt: string; expiresAt: string };

/** A link to hand to someone, or none when it went to them by email (emailSent). */
export type Link = { link?: string; emailSent: boolean };

/** Every kind of security event, by what it is about; domain.AuditKinds on the server. */
export const auditCategories = {
  signIn: ["sign_in", "sign_in_pending", "step_up", "session_revoked", "other_sessions_revoked"],
  failure: ["sign_in_failed", "password_check_failed", "locked", "mfa_failed", "passkey_cloned", "external_refused", "token_refused"],
  secondFactor: ["totp_enabled", "totp_disabled", "recovery_code_used", "passkey_added", "passkey_recovered", "second_factors_removed", "passkey_renamed", "passkey_removed"],
  account: ["registered", "password_changed", "password_reset", "external_linked", "external_unlinked", "username_changed", "account_deleted"],
  admin: ["setup", "banned", "unbanned", "group_added", "group_removed", "password_link", "recovery_link", "branding_changed"],
  invite: ["invite_created", "invite_opened", "invite_deleted", "invite_accepted"],
  provider: ["provider_added", "provider_removed", "provider_sign_in_off", "provider_sign_in_on"],
  app: ["app_signed_out", "key_rotated", "consent_granted", "consent_revoked", "app_refused", "client_created", "client_updated", "client_secret_rotated", "client_deleted", "refresh_reused"],
} as const;

export type AuditCategory = keyof typeof auditCategories;
export type AuditKind = (typeof auditCategories)[AuditCategory][number];

/** An app the person let sign them in: what it may know, since when; one that skips consent records it at each
 * sign-in, so revoking it lasts until the next. */
export type GrantedApp = { id: string; name: string; scopes: string[]; grantedAt: string; skipsConsent: boolean };

/** The way back to the app that opened the account page: its name and the page registered for it. */
export type Back = { name: string; url: string };

export type AuditEvent = {
  id: string;
  at: string;
  kind: AuditKind;
  email: string;
  actor?: string;
  ip: string;
  userAgent: string;
  detail?: string;
};

type Profile = Partial<Pick<User, "name" | "language" | "unit" | "visibility">>;

export const api = {
  authState: () => request<AuthState>("/auth/state"),
  setup: (b: { setupToken: string; email: string; name: string; username: string; password: string } & NewPasskeyFields) =>
    send<SignedIn>("POST", "/auth/setup", b),
  newAccountOptions: (b: { label: string; name: string }) => send<Ceremony<CreationOptions>>("POST", "/auth/new-account/options", b),
  login: (b: { email: string; password: string }) => send<SignedIn>("POST", "/auth/login", b),
  finishSignIn: (p: Proof) => send<User>("POST", "/auth/mfa", p),
  secondStepOptions: () => send<Ceremony<RequestOptions>>("POST", "/auth/mfa/options", {}),
  passkeySignIn: (p: Proof) => send<User>("POST", "/auth/passkey", p),
  passkeySignInOptions: () => send<Ceremony<RequestOptions>>("POST", "/auth/passkey/options", {}),
  register: (b: { email: string; name: string; username: string; password: string } & NewPasskeyFields) => send<SignedIn>("POST", "/auth/register", b),
  /** With email, the same route mails a link instead of making the account. */
  signUp: (b: { email: string; name: string; username: string; password: string }) => send<{ verify: true }>("POST", "/auth/register", b),
  verifySignUp: (b: { token: string } & NewPasskeyFields) => send<SignedIn>("POST", "/auth/register/verify", b),
  logout: () => send<void>("POST", "/auth/logout"),
  previewInvite: (token: string) => send<{ email: string }>("POST", "/invites/preview", { token }),
  acceptInvite: (b: { token: string; name: string; username: string; password: string } & NewPasskeyFields) =>
    send<SignedIn>("POST", "/invites/accept", b),
  startExternal: (id: string, b: { page: string }) => send<ExternalStart>("POST", `/auth/external/${encodeURIComponent(id)}/start`, b),
  startExternalInvite: (id: string, b: { token: string; name: string; username: string }) =>
    send<ExternalStart>("POST", `/auth/external/${encodeURIComponent(id)}/invite`, b),
  forgotPassword: (email: string) => send<void>("POST", "/auth/password/forgot", { email }),
  resetPassword: (b: { token: string; password: string }) => send<SignedIn>("POST", "/auth/password/reset", b),
  /** A reset link adds a passkey instead; `code` says the account's second factor must pass too. */
  recoverOptions: (token: string) => send<Ceremony<CreationOptions> & { code: boolean }>("POST", "/auth/recover/options", { token }),
  recover: (b: { token: string; code: string; ceremony: string; name: string; credential: unknown }) =>
    send<SignedIn>("POST", "/auth/recover", b),
  updateMe: (b: Profile) => send<User>("PATCH", "/me", b),
  deleteMe: (password: string) => send<void>("DELETE", "/me", { password }),
  changePassword: (b: { currentPassword: string; password: string }) => send<void>("PUT", "/me/password", b),
  setUsername: (username: string) => send<User>("PUT", "/me/username", { username }),
  sessions: () => request<Session[]>("/me/sessions"),
  revokeSession: (id: string) => send<void>("DELETE", `/me/sessions/${encodeURIComponent(id)}`),
  revokeOtherSessions: () => send<void>("DELETE", "/me/sessions"),
  apps: () => request<GrantedApp[]>("/me/apps"),
  revokeApp: (id: string) => send<void>("DELETE", `/me/apps/${encodeURIComponent(id)}`),
  back: (id: string) => request<Back>(`/me/back/${encodeURIComponent(id)}`),
  mfa: () => request<MFAState>("/me/mfa"),
  stepUp: (p: Proof) => send<void>("POST", "/me/mfa", p),
  stepUpOptions: () => send<Ceremony<RequestOptions>>("POST", "/me/mfa/options", {}),
  beginTOTP: (password: string) => send<{ secret: string; uri: string }>("POST", "/me/totp", { password }),
  enableTOTP: (code: string) => send<{ recoveryCodes: string[] }>("PUT", "/me/totp", { code }),
  disableTOTP: (b: { password?: string; code?: string }) => send<void>("DELETE", "/me/totp", b),
  passkeyOptions: (password: string) => send<Ceremony<CreationOptions>>("POST", "/me/passkeys/options", { password }),
  /** The account's first second factor brings its recovery codes, shown once. */
  addPasskey: (b: { ceremony: string; name: string; credential: unknown }) => send<Passkey & { recoveryCodes?: string[] }>("POST", "/me/passkeys", b),
  renamePasskey: (id: string, name: string) => send<void>("PATCH", `/me/passkeys/${encodeURIComponent(id)}`, { name }),
  deletePasskey: (id: string, password: string) => send<void>("DELETE", `/me/passkeys/${encodeURIComponent(id)}`, { password }),
  identities: () => request<Identities>("/me/identities"),
  confirm: (provider: string) => send<ExternalStart>("POST", "/me/confirm", { provider }),
  link: (provider: string, password: string) => send<ExternalStart>("POST", "/me/identities", { provider, password }),
  unlink: (id: string, password: string) => send<void>("DELETE", `/me/identities/${encodeURIComponent(id)}`, { password }),
  users: () => request<User[]>("/admin/users"),
  passwordLink: (id: string) => send<Link>("POST", `/admin/users/${encodeURIComponent(id)}/password-link`, {}),
  recoveryLink: (id: string) => send<void>("POST", `/admin/users/${encodeURIComponent(id)}/recovery-link`, {}),
  ban: (id: string, reason: string) => send<void>("PUT", `/admin/users/${encodeURIComponent(id)}/ban`, { reason }),
  unban: (id: string) => send<void>("DELETE", `/admin/users/${encodeURIComponent(id)}/ban`),
  /** admin, then the apps' declared `<client>:<name>` groups. */
  groups: () => send<string[]>("GET", "/admin/groups"),
  setBranding: (b: Branding) => send<Branding>("PUT", "/admin/branding", b),
  setLogo: (file: File) => request<Branding>("/admin/branding/logo", { method: "PUT", body: file }),
  removeLogo: () => send<Branding>("DELETE", "/admin/branding/logo"),
  setGroup: (id: string, group: string, member: boolean) =>
    send<void>(member ? "PUT" : "DELETE", `/admin/users/${encodeURIComponent(id)}/groups/${encodeURIComponent(group)}`),
  invites: () => request<Invite[]>("/admin/invites"),
  createInvite: (email: string, send_: boolean) => send<Invite & Link>("POST", "/admin/invites", { email, send: send_ }),
  deleteInvite: (id: string) => send<void>("DELETE", `/admin/invites/${encodeURIComponent(id)}`),
  providers: () => request<ExternalProvider[]>("/admin/providers"),
  addProvider: (b: ProviderInput) => send<ExternalProvider>("POST", "/admin/providers", b),
  setProviderSignIn: (id: string, on: boolean) =>
    send<void>(on ? "DELETE" : "PUT", `/admin/providers/${encodeURIComponent(id)}/sign-in-off`),
  removeProvider: (id: string) => send<void>("DELETE", `/admin/providers/${encodeURIComponent(id)}`),
  clients: () => request<AdminApp[]>("/admin/clients"),
  addClient: (b: AppSettings & { id: string; public: boolean }) => send<{ client: AdminApp; secret: string }>("POST", "/admin/clients", b),
  updateClient: (id: string, b: AppSettings) => send<AdminApp>("PUT", `/admin/clients/${encodeURIComponent(id)}`, b),
  rotateClientSecret: (id: string) => send<{ secret: string }>("POST", `/admin/clients/${encodeURIComponent(id)}/secret`, {}),
  endClientRotation: (id: string) => send<void>("DELETE", `/admin/clients/${encodeURIComponent(id)}/old-secret`),
  removeClient: (id: string) => send<void>("DELETE", `/admin/clients/${encodeURIComponent(id)}`),
  /** A page of the audit log; query holds the filters (kind, email, actor, ip, from, to, q) and before. */
  audit: (query: URLSearchParams) => request<AuditEvent[]>(`/admin/audit?${query}`),
};
