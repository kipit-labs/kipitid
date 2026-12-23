import type { CreationOptions, RequestOptions } from "./webauthn.js";
import type {
  Account,
  Agent,
  AgentConsent,
  AgentRequest,
  AuditEvent,
  Ceremony,
  Identities,
  Invite,
  MFAState,
  Passkey,
  Proof,
  SessionView,
  State,
  TOTPSetup,
} from "./types.gen.js";

/** A failed request, read from the app's error JSON ({error or message, code, params}). */
export class ApiError extends Error {
  readonly status: number;
  /** Names the error for the UI, which shows errors.<code> in its language. */
  readonly code?: string;
  /** Values the message for code is built from, e.g. a length limit. */
  readonly params?: Record<string, string | number>;

  constructor(status: number, message: string, details: { code?: string; params?: Record<string, string | number> } = {}) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = details.code;
    this.params = details.params;
  }
}

/** Fetches url with the session cookie; JSON in and out, undefined for a 204. */
export async function request<T>(url: string, init: RequestInit = {}): Promise<T> {
  const res = await fetch(url, { ...init, credentials: "same-origin" });
  if (!res.ok) {
    let body: { error?: string; message?: string; code?: string; params?: Record<string, string | number> } = {};
    try {
      body = await res.json();
    } catch {
      // Non-JSON error body.
    }
    throw new ApiError(res.status, body.error ?? body.message ?? res.statusText, body);
  }
  return res.status === 204 ? (undefined as T) : ((await res.json()) as T);
}

/** Makes a request to the app: the package's request, or the app's fetcher. */
export type Fetcher = <T>(url: string, init: RequestInit) => Promise<T>;

/** A second factor a sign-in may ask for. */
export type Method = "totp" | "recovery" | "passkey";

/** A right password on an account with a second factor: the sign-in waits for one of methods. */
export type SecondStepNeeded = { mfa: Method[] };

/** What a sign-in answers: the user (with the recovery codes a new passkey brought), or the second step it waits for. */
export type SignedIn<U = Account> = (U & { recoveryCodes?: string[] }) | SecondStepNeeded;

/** A passkey made for an account the request makes (setup, sign-up, an invite). */
export type NewPasskeyFields = { ceremony?: string; passkeyName?: string; credential?: unknown };

/** An outside provider to sign in with: the app's State hook adds them to /api/auth/state. */
export type ProviderButton = { id: string; name: string };

/** GET /api/auth/state: the module's State, its mfa the methods a sign-in waits for, with the providers the app adds. */
export type AuthState<U = Account> = Omit<State<U>, "mfa"> & { mfa?: Method[]; providers?: ProviderButton[] };

/** A link to hand to someone, or none when it went to them by email alone (emailSent). */
export type Link = { link?: string; emailSent: boolean };

/** The part of the user the account page may change with PATCH /api/me; the app's own fields come on top. */
export type Profile = { name?: string; language?: string } & Record<string, unknown>;

type NewAccount = { name: string; username: string; password: string } & NewPasskeyFields;

const json = (method: string, body?: unknown): RequestInit =>
  body === undefined ? { method } : { method, body: JSON.stringify(body), headers: { "Content-Type": "application/json" } };
const id = encodeURIComponent;

/** The account routes, over fetch (the package's request, or the app's fetcher). */
export function accountsApi(fetch: Fetcher) {
  const get = <T>(path: string) => fetch<T>(`/api${path}`, {});
  const send = <T>(method: string, path: string, body?: unknown) => fetch<T>(`/api${path}`, json(method, body));
  return {
    state: <U = Account>() => get<AuthState<U>>("/auth/state"),
    setup: (b: { setupToken: string; email: string } & NewAccount) => send<SignedIn>("POST", "/auth/setup", b),
    newAccountOptions: (b: { label: string; name: string }) => send<Ceremony & { options: CreationOptions }>("POST", "/auth/new-account/options", b),
    login: (b: { email: string; password: string }) => send<SignedIn>("POST", "/auth/login", b),
    finishSignIn: (p: Proof) => send<Account>("POST", "/auth/mfa", p),
    secondStepOptions: () => send<Ceremony & { options: RequestOptions }>("POST", "/auth/mfa/options", {}),
    passkeySignIn: (p: Proof) => send<Account>("POST", "/auth/passkey", p),
    passkeySignInOptions: () => send<Ceremony & { options: RequestOptions }>("POST", "/auth/passkey/options", {}),
    register: (b: { email: string } & NewAccount) => send<SignedIn>("POST", "/auth/register", b),
    /** With email, the same route mails a link instead of making the account, in language. */
    signUp: (b: { email: string; name: string; username: string; password: string; language: string }) => send<{ verify: true }>("POST", "/auth/register", b),
    verifySignUp: (b: { token: string } & NewPasskeyFields) => send<SignedIn>("POST", "/auth/register/verify", b),
    /** redirect: the home provider's sign-out, for a session it signed in. */
    logout: () => send<{ redirect: string } | undefined>("POST", "/auth/logout"),
    previewInvite: (token: string) => send<{ email: string }>("POST", "/invites/preview", { token }),
    acceptInvite: (b: { token: string } & NewAccount) => send<SignedIn>("POST", "/invites/accept", b),
    startExternal: (provider: string, b: { page: string }) => send<{ url: string }>("POST", `/auth/external/${id(provider)}/start`, b),
    startExternalInvite: (provider: string, b: { token: string; name: string; username: string }) =>
      send<{ url: string }>("POST", `/auth/external/${id(provider)}/invite`, b),
    /** The home provider's sign-in waiting to be linked to the account made here with its email (link_required);
     * passkey: the account can link with one of its passkeys. */
    pendingLink: () => get<{ email: string; passkey?: boolean }>("/auth/oidc/link"),
    linkHome: (password: string) => send<SignedIn>("POST", "/auth/oidc/link", { password }),
    linkHomeOptions: () => send<Ceremony & { options: RequestOptions }>("POST", "/auth/oidc/link/passkey/options", {}),
    linkHomeWithPasskey: (p: Proof) => send<SignedIn>("POST", "/auth/oidc/link/passkey", p),
    dropLink: () => send<void>("DELETE", "/auth/oidc/link"),
    forgotPassword: (email: string) => send<void>("POST", "/auth/password/forgot", { email }),
    resetPassword: (b: { token: string; password: string; email?: string }) => send<SignedIn>("POST", "/auth/password/reset", b),
    /** A reset link adds a passkey instead; `code` says the account's second factor must pass too,
     * `email` that it has none yet: the person gives one, as resetPassword asks for with email_required. */
    recoverOptions: (token: string) => send<Ceremony & { options: CreationOptions; code: boolean; email?: boolean }>("POST", "/auth/recover/options", { token }),
    recover: (b: { token: string; code: string; email?: string; ceremony: string; name: string; credential: unknown }) => send<SignedIn>("POST", "/auth/recover", b),
    updateMe: <U = Account>(b: Profile) => send<U>("PATCH", "/me", b),
    deleteMe: (password: string) => send<void>("DELETE", "/me", { password }),
    changePassword: (b: { currentPassword: string; password: string }) => send<void>("PUT", "/me/password", b),
    setUsername: <U = Account>(username: string) => send<U>("PUT", "/me/username", { username }),
    /** With email, a link goes to the new address (verify) and nothing changes until it is opened: confirmEmail. */
    changeEmail: <U = Account>(b: { email: string; password: string }) => send<U | { verify: true }>("PUT", "/me/email", b),
    confirmEmail: <U = Account>(token: string) => send<U>("POST", "/me/email/confirm", { token }),
    sessions: () => get<SessionView[]>("/me/sessions"),
    revokeSession: (session: string) => send<void>("DELETE", `/me/sessions/${id(session)}`),
    revokeOtherSessions: () => send<void>("DELETE", "/me/sessions"),
    /** The AI agents connected to the account's data (MCP), and an agent's request to be one: what to show, the answer
     * (no scope refuses), and where to send the browser with it. */
    agents: () => get<Agent[]>("/me/agents"),
    agentConsent: (r: AgentRequest) => send<AgentConsent>("POST", "/me/agents/consent", r),
    answerAgent: (request: AgentRequest, scopes: string[]) => send<{ redirect: string }>("POST", "/me/agents", { request, scopes }),
    disconnectAgent: (agent: string) => send<void>("DELETE", `/me/agents/${id(agent)}`),
    mfa: () => get<MFAState>("/me/mfa"),
    stepUp: (p: Proof) => send<void>("POST", "/me/mfa", p),
    stepUpOptions: () => send<Ceremony & { options: RequestOptions }>("POST", "/me/mfa/options", {}),
    beginTOTP: (password: string) => send<TOTPSetup>("POST", "/me/totp", { password }),
    enableTOTP: (code: string) => send<{ recoveryCodes: string[] }>("PUT", "/me/totp", { code }),
    disableTOTP: (b: { password?: string; code?: string }) => send<void>("DELETE", "/me/totp", b),
    passkeyOptions: (password: string) => send<Ceremony & { options: CreationOptions }>("POST", "/me/passkeys/options", { password }),
    /** The account's first second factor brings its recovery codes, shown once. */
    addPasskey: (b: { ceremony: string; name: string; credential: unknown }) => send<Passkey & { recoveryCodes?: string[] }>("POST", "/me/passkeys", b),
    renamePasskey: (passkey: string, name: string) => send<void>("PATCH", `/me/passkeys/${id(passkey)}`, { name }),
    deletePasskey: (passkey: string, password: string) => send<void>("DELETE", `/me/passkeys/${id(passkey)}`, { password }),
    identities: () => get<Identities>("/me/identities"),
    confirm: (provider: string) => send<{ url: string }>("POST", "/me/confirm", { provider }),
    link: (provider: string, password: string) => send<{ url: string }>("POST", "/me/identities", { provider, password }),
    unlink: (identity: string, password: string) => send<void>("DELETE", `/me/identities/${id(identity)}`, { password }),
    users: <U = Account>() => get<U[]>("/admin/users"),
    passwordLink: (user: string) => send<Link>("POST", `/admin/users/${id(user)}/password-link`, {}),
    recoveryLink: (user: string) => send<void>("POST", `/admin/users/${id(user)}/recovery-link`, {}),
    ban: (user: string, reason: string) => send<void>("PUT", `/admin/users/${id(user)}/ban`, { reason }),
    unban: (user: string) => send<void>("DELETE", `/admin/users/${id(user)}/ban`),
    /** Deletes the account as its owner would: what the app keeps of them goes too. */
    deleteUser: (user: string) => send<void>("DELETE", `/admin/users/${id(user)}`),
    userSessions: (user: string) => get<SessionView[]>(`/admin/users/${id(user)}/sessions`),
    /** Signs them out of one session, or of all without session; no ban. */
    revokeUserSessions: (user: string, session?: string) =>
      send<void>("DELETE", `/admin/users/${id(user)}/sessions${session ? `/${id(session)}` : ""}`),
    /** admin, then the other groups an admin may give. */
    groups: () => get<string[]>("/admin/groups"),
    setGroup: (user: string, group: string, member: boolean) => send<void>(member ? "PUT" : "DELETE", `/admin/users/${id(user)}/groups/${id(group)}`),
    invites: () => get<Invite[]>("/admin/invites"),
    createInvite: (email: string, mail: boolean) => send<Invite & Link>("POST", "/admin/invites", { email, send: mail }),
    deleteInvite: (invite: string) => send<void>("DELETE", `/admin/invites/${id(invite)}`),
    /** A page of the audit log; query holds the filters (kind, email, actor, ip, from, to, q) and before. */
    audit: (query: URLSearchParams) => get<AuditEvent[]>(`/admin/audit?${query}`),
  };
}

export type AccountsApi = ReturnType<typeof accountsApi>;
