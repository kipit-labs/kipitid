import type { Account, AuthState as AccountsState } from "@kipit-labs/accounts";
export { isAdmin } from "@kipit-labs/accounts";
import type { Visibility } from "@kipit-labs/social";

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

/** Fetches url, an API route, with the session cookie: the account UI's requests too, so their errors are ApiErrors. */
export async function fetchJSON<T>(url: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  // A file (a logo) goes as it is, with its own type.
  if (typeof init.body === "string") headers.set("Content-Type", "application/json");
  const res = await fetch(url, { ...init, headers, credentials: "same-origin" });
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

const request = <T>(path: string, init: RequestInit = {}) => fetchJSON<T>(`/api${path}`, init);

const send = <T>(method: string, path: string, body?: unknown) =>
  request<T>(path, { method, body: body === undefined ? undefined : JSON.stringify(body) });

export type Unit = "kg" | "lb";

/** An account, with what kipit apps share of it: unit and visibility. */
export type User = Account & { language: "" | "en" | "fr"; unit: Unit; visibility: Visibility };

/** The instance's name, its light and dark accents (#rrggbb) and its logo's hash; kipitid's own where unset. */
export type Radius = "none" | "small" | "medium" | "large" | "full";
export type Font = "geist" | "system" | "serif" | "mono";
export type Density = "comfortable" | "compact";
/** The instance's look: each field unset is kipitid's own. */
export type Theme = { accent?: string; accentDark?: string; tint?: string; radius?: Radius; font?: Font; density?: Density };
export type Branding = Theme & { name?: string; logo?: string };

export type AuthState = AccountsState<User> & {
  /** Whether kipit apps share this kipitid: unit and visibility mean something only then. */
  world?: boolean;
  branding?: Branding;
};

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
  /** Made by the provision API (kipitiny), which may delete it. */
  provisioned: boolean;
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
  /** The shared groups a restricted app lets in, next to its own. */
  allowedGroups: string[];
  /** Where kipitid pokes a kipit app after each change of people; "" for any other app. */
  poke: string;
};

/** A group that belongs to no app, and the names of the apps letting it in. */
export type SharedGroup = { name: string; members: number; apps: string[]; createdAt: string };

/** Every kind of security event, by what it is about; domain.AuditKinds on the server. */
export const auditCategories = {
  signIn: ["sign_in", "sign_in_pending", "step_up", "session_revoked", "other_sessions_revoked", "sessions_revoked"],
  failure: ["sign_in_failed", "password_check_failed", "locked", "mfa_failed", "passkey_cloned", "external_refused", "token_refused", "provision_refused"],
  secondFactor: ["totp_enabled", "totp_disabled", "recovery_code_used", "passkey_added", "passkey_recovered", "second_factors_removed", "passkey_renamed", "passkey_removed"],
  account: ["registered", "password_changed", "password_reset", "external_linked", "external_unlinked", "username_changed", "email_changed", "left_kipitid", "account_deleted"],
  admin: ["setup", "banned", "unbanned", "group_added", "group_removed", "group_created", "group_deleted", "password_link", "recovery_link", "branding_changed"],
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

export const api = {
  authState: () => request<AuthState>("/auth/state"),
  logout: () => send<void>("POST", "/auth/logout"),
  apps: () => request<GrantedApp[]>("/me/apps"),
  revokeApp: (id: string) => send<void>("DELETE", `/me/apps/${encodeURIComponent(id)}`),
  back: (id: string) => request<Back>(`/me/back/${encodeURIComponent(id)}`),
  users: () => request<User[]>("/admin/users"),
  setBranding: (b: Branding) => send<Branding>("PUT", "/admin/branding", b),
  setLogo: (file: File) => request<Branding>("/admin/branding/logo", { method: "PUT", body: file }),
  removeLogo: () => send<Branding>("DELETE", "/admin/branding/logo"),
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
  sharedGroups: () => request<SharedGroup[]>("/admin/shared-groups"),
  addSharedGroup: (name: string) => send<void>("POST", "/admin/shared-groups", { name }),
  removeSharedGroup: (name: string) => send<void>("DELETE", `/admin/shared-groups/${encodeURIComponent(name)}`),
  removeClient: (id: string) => send<void>("DELETE", `/admin/clients/${encodeURIComponent(id)}`),
  /** A page of the audit log; query holds the filters (kind, email, actor, ip, from, to, q) and before. */
  audit: (query: URLSearchParams) => request<AuditEvent[]>(`/admin/audit?${query}`),
};
