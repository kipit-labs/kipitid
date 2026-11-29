import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { api, type AuthState, type User } from "./api";

/** Pages only for the signed out, which the router leaves to App. */
export const signedOutPaths = ["/invite", "/register", "/forgot-password", "/reset-password"];

export const authQuery = { queryKey: ["auth"], queryFn: api.authState, staleTime: Infinity } as const;

/** The signed-in user; only called under the signed-in layout. */
export function useMe(): User {
  return useQuery(authQuery).data!.user!;
}

/** Puts a user just signed in, or changed, into the auth state. */
export function useSetMe() {
  const qc = useQueryClient();
  return (user: User) =>
    qc.setQueryData(authQuery.queryKey, (old?: AuthState) => ({ registrationOpen: false, emailEnabled: false, ...old, setupRequired: false, user }));
}

/** A credentials form: signs in with the user mutationFn returns. */
export function useSignIn<T>(mutationFn: (v: T) => Promise<User>) {
  const setMe = useSetMe();
  return useMutation({ meta: { error: false }, mutationFn, onSuccess: setMe });
}

/** The token of an invite or password link, which rides in the URL fragment (browsers never send it to a server);
 * taken off the address bar once read, so it doesn't stay in history or a shared screen. */
export function useLinkToken(): string {
  const [token] = useState(() => new URLSearchParams(window.location.hash.slice(1)).get("token") ?? "");
  useEffect(() => {
    if (window.location.hash) window.history.replaceState(window.history.state, "", window.location.pathname + window.location.search);
  }, []);
  return token;
}
