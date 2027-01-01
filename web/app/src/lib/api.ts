import type { Account, AuthState as AccountsState } from "@kipit-labs/accounts";
export { isAdmin } from "@kipit-labs/accounts";
import type { AppTheme } from "@kipit-labs/kipitidy/app-theme";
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

/** An account, with what kipit apps share of it: unit and visibility; picture is its version. */
export type User = Account & { language: "" | "en" | "fr"; unit: Unit; visibility: Visibility; picture?: string };

/** The instance's theme, name and logo's hash; kipitid's own where unset. */
export type Branding = AppTheme & { name?: string; logo?: string };

export type AuthState = AccountsState<User> & {
  /** Whether kipit apps share this kipitid: unit and visibility mean something only then. */
  world?: boolean;
  branding?: Branding;
  /** Whether people can have a picture (KIPITID_S3_ENDPOINT). */
  pictures?: boolean;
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
  /** A kipit app too old to know blocks. */
  noBlocks: boolean;
  /** A kipit app that takes this server's theme. */
  theme: boolean;
  /** The kipit apps this one may use, as the people signed in to it. */
  calls: { app: string; write: boolean; full: boolean }[];
  /** The hash of the logo an admin gave it. */
  logo?: string;
  /** How many secrets work: two during a rotation. */
  secrets: number;
  createdAt?: string;
};
/** What a kipit app may do in another; write reads too. */
export type CallAccess = "none" | "read" | "write" | "full";
/** What an admin sets of an app made in the panel. */
export type AppSettings = {
  name: string;
  /** The page it opens on; "" is its first web page among the sign-out redirect URIs. */
  url: string;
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

/** An app the person let sign them in: what it may know, since when; one that skips consent records it at each
 * sign-in, so revoking it lasts until the next. */
export type GrantedApp = { id: string; name: string; scopes: string[]; grantedAt: string; skipsConsent: boolean };

/** An app the person may sign in to: where it opens, and the hash of the logo an admin gave it. */
export type OpenApp = { id: string; name: string; url: string; logo?: string };

/** The way back to the app that opened the account page: its name and the page registered for it. */
export type Back = { name: string; url: string };

export const api = {
  authState: () => request<AuthState>("/auth/state"),
  logout: () => send<void>("POST", "/auth/logout"),
  apps: () => request<GrantedApp[]>("/me/apps"),
  revokeApp: (id: string) => send<void>("DELETE", `/me/apps/${encodeURIComponent(id)}`),
  openApps: () => request<OpenApp[]>("/me/open-apps"),
  back: (id: string) => request<Back>(`/me/back/${encodeURIComponent(id)}`),
  setPicture: (jpeg: Blob) => request<User>("/me/picture", { method: "PUT", body: jpeg }),
  removePicture: () => send<User>("DELETE", "/me/picture"),
  removePictureOf: (id: string) => send<void>("DELETE", `/admin/users/${encodeURIComponent(id)}/picture`),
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
  setClientTheme: (id: string, on: boolean) => send<void>("PUT", `/admin/clients/${encodeURIComponent(id)}/theme`, { on }),
  setClientCall: (id: string, app: string, access: CallAccess) =>
    send<void>("PUT", `/admin/clients/${encodeURIComponent(id)}/calls/${encodeURIComponent(app)}`, { access }),
  setClientLogo: (id: string, file: File) => request<void>(`/admin/clients/${encodeURIComponent(id)}/logo`, { method: "PUT", body: file }),
  removeClientLogo: (id: string) => send<void>("DELETE", `/admin/clients/${encodeURIComponent(id)}/logo`),
  sharedGroups: () => request<SharedGroup[]>("/admin/shared-groups"),
  addSharedGroup: (name: string) => send<void>("POST", "/admin/shared-groups", { name }),
  removeSharedGroup: (name: string) => send<void>("DELETE", `/admin/shared-groups/${encodeURIComponent(name)}`),
  removeClient: (id: string) => send<void>("DELETE", `/admin/clients/${encodeURIComponent(id)}`),
};
