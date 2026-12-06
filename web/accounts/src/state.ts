import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";

import { accountsApi, ApiError, request, type AuthState, type SignedIn } from "./api.js";
import { useAccounts } from "./context.js";
import { codeOf, isHttpError } from "./errors.js";
import type { Account } from "./types.gen.js";

/** The query keys of the package: the app invalidates them, or reads them with its own queries. */
export const accountsKeys = {
  /** GET /api/auth/state: the sign-in pages' state and the signed-in user. */
  state: ["auth"] as const,
  mfa: ["mfa"] as const,
  identities: ["identities"] as const,
  sessions: ["sessions"] as const,
  /** Why the account's admin pages or second factors wait for the person to confirm it's them; false when they don't. */
  stepUp: ["stepUp"] as const,
  /** Recovery codes a sign-in brought, shown before it goes on. */
  newRecoveryCodes: ["newRecoveryCodes"] as const,
  /** Every admin query, the app's own too: refetched once the admin confirmed it's them. */
  admin: ["admin"] as const,
  users: ["admin", "users"] as const,
  userSessions: (user: string) => ["admin", "users", user, "sessions"] as const,
  invites: ["admin", "invites"] as const,
  groups: ["admin", "groups"] as const,
  audit: ["admin", "audit"] as const,
  kipitid: ["admin", "kipitid"] as const,
};

/**
 * The errors that send the person to confirm it's them: a second factor passed too long ago (step_up_required), a
 * provider sign-in again for an account without a password (confirm_required), and for an admin of the home
 * provider's, a sign-in there again (reauth_required) or one with a second factor (provider_mfa_required).
 */
export const stepUpCodes = ["step_up_required", "confirm_required", "reauth_required", "provider_mfa_required"] as const;
export type StepUpReason = (typeof stepUpCodes)[number];

/** Turns the admin pages (and the second factors) to asking the person to confirm it's them, when err asks for it. */
export function noteStepUp(qc: QueryClient, err: unknown) {
  const code = codeOf(err);
  if (stepUpCodes.includes(code as StepUpReason)) qc.setQueryData(accountsKeys.stepUp, code);
}

/** Refetches the sign-in state when err says the session (or the sign-in waiting for its second step) is gone: the
 * app falls back to its sign-in, whether or not its own error handler does. */
export function noteSignedOut(qc: QueryClient, err: unknown) {
  if (isHttpError(err) && (err.status === 401 || err.code === "signed_out")) void qc.invalidateQueries({ queryKey: accountsKeys.state });
}

/** The account routes, through the app's fetcher; an error asking to confirm it's them turns the pages to it, one
 * saying the session is gone refetches the sign-in state. */
export function useApi() {
  const { fetcher } = useAccounts();
  const qc = useQueryClient();
  return useMemo(() => {
    const send = fetcher ?? request;
    return accountsApi(async <T>(url: string, init: RequestInit) => {
      try {
        return await send<T>(url, init);
      } catch (err) {
        noteStepUp(qc, err);
        noteSignedOut(qc, err);
        throw err;
      }
    });
  }, [fetcher, qc]);
}

/** GET /api/auth/state, with the app's own fields (S). */
export function useAuthState<S extends AuthState<Account> = AuthState>() {
  const api = useApi();
  return useQuery({ queryKey: accountsKeys.state, queryFn: () => api.state() as Promise<S>, staleTime: Infinity });
}

/** Why the person must confirm it's them before going on, if they must. */
export function useStepUp(): StepUpReason | false {
  return useQuery({ queryKey: accountsKeys.stepUp, queryFn: () => false as StepUpReason | false, initialData: false, staleTime: Infinity }).data ?? false;
}

/** The signed-in user; only called where someone is signed in. */
export function useMe<U extends Account = Account>(): U {
  const user = useAuthState<AuthState<U>>().data?.user;
  // Signing out resets the auth query: a page can render once more before the app takes it down, with the last user.
  const [last, setLast] = useState(user);
  if (user && user !== last) setLast(user);
  return (user ?? last)!;
}

/** Puts a user just signed in, or changed, into the auth state. */
export function useSetMe() {
  const qc = useQueryClient();
  return <U extends Account>(user: U) =>
    qc.setQueryData(accountsKeys.state, (old?: AuthState<U>) => ({ registrationOpen: false, emailEnabled: false, passkeys: false, ...old, setupRequired: false, mfa: undefined, user }));
}

/** Recovery codes a passkey just made brought, with the sign-in they hold up until they are saved (NewRecoveryCodes). */
export type NewCodes = { codes: string[]; user: Account; to: string | null };

export function useNewCodes() {
  return useQuery({ queryKey: accountsKeys.newRecoveryCodes, queryFn: () => null as NewCodes | null, initialData: null, staleTime: Infinity }).data;
}

/** Signs user in; to, the page afterSignIn gave when the sign-in succeeded, is loaded instead when there is one. */
export function useFinishSignIn() {
  const api = useApi();
  const setMe = useSetMe();
  const qc = useQueryClient();
  return async (user: Account, to: string | null) => {
    if (to) return window.location.assign(to);
    // The signed-out state's flags (atProvider, adminAccess…) aren't the new session's: the server says those.
    await qc.fetchQuery({ queryKey: accountsKeys.state, queryFn: () => api.state(), staleTime: 0 }).catch(() => setMe(user));
  };
}

/** A credentials form: signs in with the user mutationFn returns, or moves on to the second step it asks for. The
 * recovery codes a new passkey brought are shown first. */
export function useSignIn<T>(mutationFn: (v: T) => Promise<SignedIn>) {
  const { afterSignIn } = useAccounts();
  const finish = useFinishSignIn();
  const qc = useQueryClient();
  return useMutation({
    meta: { error: false },
    mutationFn,
    onSuccess: (r) => {
      // A user has an id; a second step only its methods (a user's mfa is a flag).
      if (!("id" in r)) return void qc.setQueryData(accountsKeys.state, (old?: AuthState) => old && { ...old, mfa: r.mfa });
      const { recoveryCodes, ...user } = r;
      const to = afterSignIn?.() || null;
      if (recoveryCodes?.length) return void qc.setQueryData(accountsKeys.newRecoveryCodes, { codes: recoveryCodes, user, to });
      return finish(user, to);
    },
  });
}

/** Signs out of this browser: every query starts over, so the app shows its sign-in; a session the home provider
 * signed in goes on to sign out there too. */
export function useSignOut(onError?: (err: unknown) => void) {
  const api = useApi();
  const qc = useQueryClient();
  return useMutation({
    meta: { error: false },
    mutationFn: api.logout,
    onSuccess: (r) => (r?.redirect ? window.location.assign(r.redirect) : qc.resetQueries()),
    onError,
  });
}

/** The account's second factors. */
export function useMFA() {
  const api = useApi();
  return useQuery({ queryKey: accountsKeys.mfa, queryFn: api.mfa });
}

/** The account's linked identities, and whether it has a password. */
export function useIdentities(enabled = true) {
  const api = useApi();
  return useQuery({ queryKey: accountsKeys.identities, queryFn: api.identities, enabled });
}

/** Whether the signed-in account signs in at the home provider alone (State.atProvider), unless the app says. */
export function useAtProvider(): boolean {
  const own = useAccounts().atProvider;
  const said = !!useAuthState().data?.atProvider;
  return own ?? said;
}

/** Whether the account has a password to confirm changes with; one without confirms at a provider instead. */
export function useHasPassword(): boolean {
  const { providers = true } = useAccounts();
  const atProvider = useAtProvider();
  // Without outside providers the route isn't served, and every account but the home provider's has a password.
  const ids = useIdentities(providers && !atProvider).data;
  return !atProvider && (ids?.password ?? true);
}

/** Refetches what changes with a second factor: the account's list, and the user's mfa flag. */
export function useMFAChanged() {
  const qc = useQueryClient();
  return () => Promise.all([qc.invalidateQueries({ queryKey: accountsKeys.mfa }), qc.invalidateQueries({ queryKey: accountsKeys.state })]);
}

/** Saves the user's own fields (PATCH /api/me, served when the app has an UpdateMe hook): name, language, the app's.
 * onError shows why it failed, e.g. useErrorToast()(title). */
export function useUpdateMe<U extends Account = Account>(onError?: (err: unknown) => void) {
  const api = useApi();
  const setMe = useSetMe();
  const { i18n } = useTranslation();
  const { onLanguage = (lng: string) => void i18n.changeLanguage(lng) } = useAccounts();
  return useMutation({
    meta: { error: false },
    mutationFn: (b: Partial<U>) => api.updateMe<U>(b),
    onSuccess: (user) => {
      setMe(user);
      if (user.language) onLanguage?.(user.language);
    },
    onError,
  });
}

/** The token of an invite or password link, which rides in the URL fragment (browsers never send it to a server);
 * taken off the address bar once read, so it doesn't stay in history or a shared screen. The tab keeps it, so a reload
 * (or a phone reviving a tab) still has it, until forget is called once the link did its job. */
export function useLinkToken(): readonly [token: string, forget: () => void] {
  // The page's path as opened: forget may run after a navigation.
  const [{ token, path }] = useState(() => ({ token: linkToken(window.location.hash, tabStore(), window.location.pathname), path: window.location.pathname }));
  useEffect(() => {
    if (window.location.hash) window.history.replaceState(window.history.state, "", window.location.pathname + window.location.search);
  }, []);
  return [token, () => forgetLinkToken(tabStore(), path)] as const;
}

/** The tab's sessionStorage, undefined when site data is blocked: the token then lasts as long as the page. */
function tabStore(): Storage | undefined {
  try {
    return window.sessionStorage;
  } catch {
    return undefined;
  }
}

/** The fragment's token, kept in store under path; with none in the fragment, the one kept. */
export function linkToken(hash: string, store: Pick<Storage, "getItem" | "setItem"> | undefined, path: string): string {
  const key = `linkToken:${path}`;
  const fromLink = new URLSearchParams(hash.slice(1)).get("token");
  try {
    if (fromLink) store?.setItem(key, fromLink);
    return fromLink ?? store?.getItem(key) ?? "";
  } catch {
    return fromLink ?? "";
  }
}

/** Drops the token kept for path: used, it would only show a dead link's error on the next visit. */
export function forgetLinkToken(store: Pick<Storage, "removeItem"> | undefined, path: string) {
  try {
    store?.removeItem(`linkToken:${path}`);
  } catch {
    // Blocked site data: nothing was kept.
  }
}

/** The code of a failed provider sign-in the app sent the browser back with (?external_error=), and the query
 * without it. */
export function externalError(search: string): { code: string | null; search: string } {
  const q = new URLSearchParams(search);
  const code = q.get("external_error");
  q.delete("external_error");
  const rest = q.toString();
  return { code, search: rest && `?${rest}` };
}

/** What kipitid sent the browser back with (?kipitid=connected or ?kipitid_error=), and the query without it. */
export function connectResult(search: string): { connected: boolean; code: string | null; search: string } {
  const q = new URLSearchParams(search);
  const connected = q.get("kipitid") === "connected";
  const code = q.get("kipitid_error");
  q.delete("kipitid");
  q.delete("kipitid_error");
  const rest = q.toString();
  return { connected, code, search: rest && `?${rest}` };
}

/** Why the provider sign-in that sent the browser here failed, if it did; taken off the address bar once read. */
export function useExternalError(): ApiError | null {
  const [error] = useState(() => {
    const { code } = externalError(window.location.search);
    return code ? new ApiError(400, code, { code }) : null;
  });
  useEffect(() => {
    const { code, search } = externalError(window.location.search);
    const { pathname, hash } = window.location;
    if (code) window.history.replaceState(window.history.state, "", pathname + search + hash);
  }, []);
  return error;
}

/** Sends the browser to the provider page start answers with. */
export function useStartExternal<T>(start: (v: T) => Promise<{ url: string }>) {
  return useMutation({ meta: { error: false }, mutationFn: start, onSuccess: ({ url }) => window.location.assign(url) });
}
