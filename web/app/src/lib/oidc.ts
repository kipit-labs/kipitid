import { ApiError } from "./api";

/** What the consent screen of an app's sign-in shows. */
export type Screen = { app: string; host: string; scopes: string[] };

/** Calls kipitid's own OpenID Connect pages (/oidc/…), which answer the web app in JSON. */
export async function oidc<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`/oidc/${path}`, { ...init, credentials: "same-origin" });
  if (!res.ok) throw new ApiError(res.status, await res.text());
  return (await res.json()) as T;
}

/** The consent screen of request id: the app's name among it. */
export const screenQuery = (id: string) =>
  ({ queryKey: ["consent", id], queryFn: () => oidc<Screen>(`consent?id=${encodeURIComponent(id)}`), retry: false }) as const;
