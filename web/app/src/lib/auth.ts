import { useMe as useAccount } from "@kipit-labs/accounts";

import { api, type User } from "./api";

/** Pages only for the signed out, which the router leaves to App. */
export const signedOutPaths = ["/invite", "/register", "/forgot-password", "/reset-password", "/verify-email"];

/** The sign-in state with kipitid's own fields; the accounts package reads the same query. */
export const authQuery = { queryKey: ["auth"], queryFn: api.authState, staleTime: Infinity } as const;

/** The signed-in user; only called under the signed-in layout. */
export const useMe = () => useAccount<User>();

/** The app sign-in kipitid sent the browser here for (`/?authRequest=`), if any. */
export function pendingAuthRequest(search = window.location.search): string | null {
  return new URLSearchParams(search).get("authRequest");
}

/** Where a sign-in goes on to: kipitid completes the app's sign-in that is waiting and sends the browser back to it
 * with its code. */
export function afterSignIn(search = window.location.search): string | null {
  const id = pendingAuthRequest(search);
  return id && `/oidc/login?id=${encodeURIComponent(id)}`;
}

/** The app asks the signed-in user to sign in again (prompt=login, max_age): kipitid's sign-in shows even so. */
export function signInAgain(search = window.location.search): boolean {
  const q = new URLSearchParams(search);
  return q.has("authRequest") && q.get("login") === "1";
}

/** The apps the person allowed to sign them in. */
export const appsQuery = { queryKey: ["apps"], queryFn: api.apps } as const;

/** Whether /sign-out was opened by an app's end-session request rather than by hand. */
export const appSignOut = (search: string) => ["client_id", "id_token_hint", "post_logout_redirect_uri"].some((k) => new URLSearchParams(search).has(k));
