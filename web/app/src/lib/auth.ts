import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { ApiError, api, type AuthState, type SignedIn, type User } from "./api";

/** Pages only for the signed out, which the router leaves to App. */
export const signedOutPaths = ["/invite", "/register", "/forgot-password", "/reset-password", "/verify-email"];

export const authQuery = { queryKey: ["auth"], queryFn: api.authState, staleTime: Infinity } as const;

/** The signed-in user; only called under the signed-in layout. */
export function useMe(): User {
  const user = useQuery(authQuery).data?.user;
  // Signing out resets the auth query: a page can render once more before App takes it down, with the last user.
  const [last, setLast] = useState(user);
  if (user && user !== last) setLast(user);
  return (user ?? last)!;
}

/** Puts a user just signed in, or changed, into the auth state. */
export function useSetMe() {
  const qc = useQueryClient();
  return (user: User) =>
    qc.setQueryData(authQuery.queryKey, (old?: AuthState) => ({ registrationOpen: false, emailEnabled: false, ...old, setupRequired: false, mfa: undefined, user }));
}

/** The app sign-in kipitid sent the browser here for (`/?authRequest=`), if any. */
export function pendingAuthRequest(search = window.location.search): string | null {
  return new URLSearchParams(search).get("authRequest");
}

/** The app asks the signed-in user to sign in again (prompt=login, max_age): kipitid's sign-in shows even so. */
export function signInAgain(search = window.location.search): boolean {
  const q = new URLSearchParams(search);
  return q.has("authRequest") && q.get("login") === "1";
}

/** Recovery codes a passkey just made brought, with the sign-in they hold up until they are saved (NewRecoveryCodes). */
export type NewCodes = { codes: string[]; user: User; authRequest: string | null };
export const newCodesQuery = { queryKey: ["newRecoveryCodes"], queryFn: () => null as NewCodes | null, initialData: null, staleTime: Infinity } as const;

/** Signs user in; once signed in, goes back to the app that asked (authRequest), if one did. */
export function useFinishSignIn() {
  const setMe = useSetMe();
  return (user: User, authRequest: string | null) => {
    // kipitid completes the app's sign-in and sends the browser back to it with its code.
    if (authRequest) window.location.assign(`/oidc/login?id=${encodeURIComponent(authRequest)}`);
    else setMe(user);
  };
}

/** A credentials form: signs in with the user mutationFn returns, or moves on to the second step it asks for. The
 * recovery codes a new passkey brought are shown first. */
export function useSignIn<T>(mutationFn: (v: T) => Promise<SignedIn>) {
  const finish = useFinishSignIn();
  const qc = useQueryClient();
  return useMutation({
    meta: { error: false },
    mutationFn,
    onSuccess: (r) => {
      // A user has an id; a second step only its methods (a user's mfa is a flag).
      if (!("id" in r)) return void qc.setQueryData(authQuery.queryKey, (old?: AuthState) => old && { ...old, mfa: r.mfa });
      const { recoveryCodes, ...user } = r;
      if (recoveryCodes?.length) return void qc.setQueryData(newCodesQuery.queryKey, { codes: recoveryCodes, user, authRequest: pendingAuthRequest() });
      finish(user, pendingAuthRequest());
    },
  });
}

/** The account's linked identities, and whether it has a password. */
export const identitiesQuery = { queryKey: ["identities"], queryFn: api.identities } as const;

/** Whether the account has a password to confirm changes with; one without confirms at a provider instead. */
export function useHasPassword(): boolean {
  return useQuery(identitiesQuery).data?.password ?? true;
}

/** The second factors of the signed-in user. */
export const mfaQuery = { queryKey: ["mfa"], queryFn: api.mfa } as const;

/** The apps the person allowed to sign them in. */
export const appsQuery = { queryKey: ["apps"], queryFn: api.apps } as const;

/** Whether an admin action was refused for want of a recent second factor (step_up_required): the admin pages ask
 * for one then. Set by the query client's error handler. */
export const stepUpQuery = { queryKey: ["stepUp"], queryFn: () => false, initialData: false, staleTime: Infinity } as const;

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

/** Whether /sign-out was opened by an app's end-session request rather than by hand. */
export const appSignOut = (search: string) => ["client_id", "id_token_hint", "post_logout_redirect_uri"].some((k) => new URLSearchParams(search).has(k));

/** Refetches what changes with a second factor: the account's list, and the user's mfa flag. */
export function useMFAChanged() {
  const qc = useQueryClient();
  return () => Promise.all([qc.invalidateQueries({ queryKey: ["mfa"] }), qc.invalidateQueries({ queryKey: ["auth"] })]);
}

/** The code of a failed provider sign-in kipitid sent the browser back with (?external_error=), and the query
 * without it. */
export function externalError(search: string): { code: string | null; search: string } {
  const q = new URLSearchParams(search);
  const code = q.get("external_error");
  q.delete("external_error");
  const rest = q.toString();
  return { code, search: rest && `?${rest}` };
}

/** Why the provider sign-in that sent the browser here failed, if it did; taken off the address bar once read. */
export function useExternalError(): ApiError | null {
  const [error] = useState(() => {
    const { code } = externalError(window.location.search);
    return code ? new ApiError(400, code, code) : null;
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
