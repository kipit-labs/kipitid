import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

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
