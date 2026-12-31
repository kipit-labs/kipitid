// The visitor's side of the demo, free of its server so other builds drop it: who they are signed in as, and the
// made-up app that signs people in with kipitid.
import type { Answer } from "./protocol";

/** Everyone's password in the demo. */
export const password = "demopassword";
export const admin = "nora@example.com";
export const member = "maya@example.com";

/** A browser's requests, straight to the demo's server. */
export type Send = (method: string, path: string, init?: { headers?: Record<string, string>; body?: BodyInit }) => Promise<Answer>;

/** An app as the server knows it; without a secret, PKCE is its proof. */
export type Client = { id: string; redirectURI: string; scope: string; secret?: string };

/** The made-up app a visitor can open (DemoApp.tsx). */
export const recipes = { id: "recipes", redirectURI: "https://recipes.example.com/callback", scope: "openid profile email groups" } satisfies Client;

export type Claims = { sub: string; name?: string; email?: string; groups?: string[] };

const text = (a: Answer) => new TextDecoder().decode(a.body);
const base64url = (b: Uint8Array) => btoa(String.fromCharCode(...b)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");

/** Where an app sends a browser to sign in, and what proves later that it was this app. */
export async function authorize({ id, redirectURI, scope }: Client) {
  const verifier = base64url(crypto.getRandomValues(new Uint8Array(32)));
  const challenge = base64url(new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(verifier))));
  const query = { client_id: id, redirect_uri: redirectURI, response_type: "code", scope, state: verifier.slice(0, 8), code_challenge: challenge, code_challenge_method: "S256" };
  return { verifier, url: `/oidc/authorize?${new URLSearchParams(query)}` };
}

/** Follows the server's redirects from url as a browser does, to the first address that isn't one of its /oidc pages. */
export async function follow(send: Send, url: string): Promise<URL> {
  for (;;) {
    const to = new URL(url, location.origin);
    if (to.origin !== location.origin || !to.pathname.startsWith("/oidc/")) return to;
    const answer = await send("GET", to.pathname + to.search);
    const next = answer.headers.find(([k]) => k === "Location")?.[1];
    if (!next) throw new Error(text(answer));
    url = next;
  }
}

/** The app's server's part: the code against tokens, then who signed in. */
export async function redeem(send: Send, { id, redirectURI, secret }: Client, code: string, verifier: string): Promise<Claims> {
  const form = { grant_type: "authorization_code", code, redirect_uri: redirectURI, code_verifier: verifier, client_id: id, ...(secret && { client_secret: secret }) };
  const tokens = await send("POST", "/oidc/token", { body: new URLSearchParams(form) });
  if (tokens.status !== 200) throw new Error(text(tokens));
  const { access_token } = JSON.parse(text(tokens)) as { access_token: string };
  return JSON.parse(text(await send("GET", "/oidc/userinfo", { headers: { Authorization: `Bearer ${access_token}` } }))) as Claims;
}

/** The made-up app in this tab: who it signed in, or why it couldn't. */
export const app: { user?: Claims; refused?: boolean; verifier: string } = { verifier: "" };

/** Whether this browser lets the demo take the place of the server's own pages (main.ts). */
export const canOpenApp = () => "navigation" in window;

/** The made-up app's sign-in button: off to kipitid's authorize page. */
export async function signInToApp() {
  const { verifier, url } = await authorize(recipes);
  app.verifier = verifier;
  location.assign(url);
}
