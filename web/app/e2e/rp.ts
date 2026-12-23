import { createHash, randomBytes } from "node:crypto";
import { createServer, type IncomingMessage, type Server, type ServerResponse } from "node:http";

/** kipitid's port in the tests (E2E_PORT, for runs side by side); the app's is the next one. */
/** KIPITID_PROVISION_SECRET in playwright.config.ts: for these tests only. */
export const PROVISION_SECRET = "e2e-provision-secret-of-32-characters-or-more";
export const E2E_PORT = Number(process.env.E2E_PORT || 8093);
export const RP = `http://localhost:${E2E_PORT + 1}`;
/** The app as kipitid knows it (KIPITID_CLIENTS in playwright.config.ts). */
export const RP_CLIENT = { id: "e2e-trail", secret: "e2e-trail-secret-0123456789abcdef0123456789" };
/** The same app signing in as an oidc client, any app: it goes through the consent screen (/login?as=gallery). */
export const RP_OIDC_CLIENT = { id: "e2e-gallery", secret: "e2e-gallery-secret-0123456789abcdef01234567" };
/** The same app again as a restricted oidc client: only members of its group "user" may sign in (/login?as=vault). */
export const RP_RESTRICTED_CLIENT = { id: "e2e-vault", secret: "e2e-vault-secret-0123456789abcdef0123456789ab" };
/** And as an oidc client taking only sign-ins with a second factor (/login?as=locker). */
export const RP_MFA_CLIENT = { id: "e2e-locker", secret: "e2e-locker-secret-0123456789abcdef0123456789a" };
/** Apps made in the admin panel during a test, by the name /login?as= takes (unique to the test, as tests run side by side): set with registerClient. */
const panelClients = new Map<string, typeof RP_CLIENT>();
const clientOf = (as: string | null) =>
  panelClients.get(as ?? "") ?? ({ gallery: RP_OIDC_CLIENT, vault: RP_RESTRICTED_CLIENT, locker: RP_MFA_CLIENT })[as ?? ""] ?? RP_CLIENT;

/** Has the app sign in as a client made in the admin panel with /login?as=<as>, with the secret it showed ("" for a
 * public one). */
export async function registerClient(as: string, client: typeof RP_CLIENT) {
  const res = await fetch(`${RP}/e2e/client?${new URLSearchParams({ as, ...client })}`, { method: "POST" });
  if (!res.ok) throw new Error(`registerClient: ${res.status}`);
}
const basic = (c: typeof RP_CLIENT) => `Basic ${btoa(`${c.id}:${c.secret}`)}`;

const b64url = (b: Buffer) => b.toString("base64url");
const random = () => b64url(randomBytes(24));

/** The app's copy of kipitid's people (name by subject), kept by the sync: a snapshot, then the changes after its
 * cursor, pulled when kipitid pokes. */
const people = new Map<string, string>();
/** The sessions kipitid's sync ended: those signed in from an ended kipitid session (its sid), and, by subject, all
 * of a person's signed in before a time (a ban, a sign-out everywhere, a snapshot). */
const endedSids = new Set<string>();
const endedBefore = new Map<string, number>();
let sync: { epoch: string; cursor: number } | undefined;
let pulling = Promise.resolve();

async function api(kipitid: string, path: string) {
  return fetch(`${kipitid}/api/v1${path}`, { headers: { Authorization: basic(RP_CLIENT) } });
}

async function pull(kipitid: string) {
  for (;;) {
    const res = sync && (await api(kipitid, `/changes?after=${sync.cursor}`));
    if (!res || res.status === 410) {
      const snap = await (await api(kipitid, "/snapshot")).json();
      people.clear();
      for (const u of snap.users) {
        people.set(u.subject, u.name);
        if (u.sessionsRevokedAt) endedBefore.set(u.subject, Date.parse(u.sessionsRevokedAt));
      }
      sync = { epoch: snap.epoch, cursor: snap.cursor };
      continue;
    }
    if (!res.ok) throw new Error(`changes: ${res.status}`);
    const ch = await res.json();
    if (ch.epoch !== sync!.epoch) {
      sync = undefined;
      continue;
    }
    for (const e of ch.events) {
      if (e.kind === "user.upserted" && e.user) people.set(e.subject, e.user.name);
      if (e.kind === "user.deleted") people.delete(e.subject);
      if (e.kind === "user.sessions_revoked" && e.sid) endedSids.add(e.sid);
      else if (e.kind === "user.sessions_revoked" || e.kind === "user.banned") endedBefore.set(e.subject, Date.parse(e.at));
    }
    sync!.cursor = ch.cursor;
    if (!ch.more) return;
  }
}

/** A tiny app signing in through kipitid, as kipitrek will: the code flow with PKCE, state and nonce, the issuer
 * checked in the response, and its own session in a cookie; the people it shows by kipitid's sync. The ID token's
 * signature is the Go journey's to check. */
export function startRP(kipitid: string): Promise<Server> {
  const server = createServer((req, res) => {
    handle(kipitid, req, res).catch((e: Error) => page(res, 500, `<h1>Trail</h1><p>Error: ${escape(e.message)}</p>`));
  });
  return new Promise((resolve) => server.listen(new URL(RP).port, () => resolve(server)));
}

async function handle(kipitid: string, req: IncomingMessage, res: ServerResponse) {
  const url = new URL(req.url ?? "/", RP);
  const cookies = new Map((req.headers.cookie ?? "").split(/;\s*/).filter(Boolean).map((c) => c.split("=", 2) as [string, string]));
  switch (url.pathname) {
    case "/": {
      const session = cookies.get("rp_session");
      const s = session && JSON.parse(Buffer.from(session, "base64url").toString());
      if (!s || endedSids.has(s.sid) || s.at < (endedBefore.get(s.sub) ?? 0))
        return page(res, 200, `<h1>Trail</h1><p>Signed out of Trail.</p><a href="/login">Sign in with kipitid</a>`);
      const { sub, name, email, picture } = s;
      const known = people.get(sub) ?? name;
      return page(res, 200, `<h1>Trail</h1><p>Signed in as ${escape(known)} (${escape(email)})</p>${picture ? `<img alt="Picture" src="${escape(picture)}">` : ""}<a href="/logout">Sign out</a>`);
    }
    case "/login": {
      const [state, nonce, verifier] = [random(), random(), random()];
      const challenge = b64url(createHash("sha256").update(verifier).digest());
      const as = url.searchParams.get("as") ?? "trail";
      const q = new URLSearchParams({ client_id: clientOf(as).id, redirect_uri: `${RP}/callback`, response_type: "code",
        scope: `openid profile email${url.searchParams.has("offline") ? " offline_access" : ""}`, state, nonce, code_challenge: challenge, code_challenge_method: "S256" });
      const prompt = url.searchParams.get("prompt");
      if (prompt) q.set("prompt", prompt);
      return redirect(res, `${kipitid}/oidc/authorize?${q}`, [`rp_flow=${state}.${nonce}.${verifier}.${as}; Path=/; HttpOnly`]);
    }
    case "/callback": {
      const [state, nonce, verifier, as] = (cookies.get("rp_flow") ?? "").split(".");
      const client = clientOf(as);
      if (url.searchParams.get("iss") !== kipitid) throw new Error("wrong issuer");
      if (!state || url.searchParams.get("state") !== state) throw new Error("wrong state");
      const refused = url.searchParams.get("error");
      if (refused) return page(res, 200, `<h1>Trail</h1><p>kipitid answered ${escape(refused)}.</p>`);
      // A public client (no secret) names itself in the form: PKCE is its proof.
      const token = await fetch(`${kipitid}/oidc/token`, {
        method: "POST",
        headers: { ...(client.secret && { Authorization: basic(client) }), "Content-Type": "application/x-www-form-urlencoded" },
        body: new URLSearchParams({ grant_type: "authorization_code", code: url.searchParams.get("code") ?? "",
          redirect_uri: `${RP}/callback`, code_verifier: verifier, ...(!client.secret && { client_id: client.id }) }),
      });
      if (!token.ok) throw new Error(`token: ${token.status} ${await token.text()}`);
      const { id_token: idToken, refresh_token: refresh } = await token.json();
      const claims = JSON.parse(Buffer.from(idToken.split(".")[1], "base64url").toString());
      if (claims.iss !== kipitid || claims.aud !== client.id && !claims.aud?.includes?.(client.id) || claims.nonce !== nonce)
        throw new Error("wrong ID token");
      const session = b64url(Buffer.from(JSON.stringify({ sub: claims.sub, name: claims.name, email: claims.email, picture: claims.picture, sid: claims.sid,
        at: Date.now(), idToken, as, refresh })));
      return redirect(res, "/", [`rp_session=${session}; Path=/; HttpOnly`, "rp_flow=; Path=/; Max-Age=0"]);
    }
    case "/e2e/client": {
      if (req.method !== "POST") break;
      const q = url.searchParams;
      panelClients.set(q.get("as")!, { id: q.get("id")!, secret: q.get("secret")! });
      res.writeHead(204);
      return res.end();
    }
    // With /login?offline: new tokens while the person is away, the next refresh token kept.
    case "/refresh": {
      const s = JSON.parse(Buffer.from(cookies.get("rp_session") ?? "", "base64url").toString() || "{}");
      if (!s.refresh) return page(res, 200, "<h1>Trail</h1><p>No refresh token.</p>");
      const client = clientOf(s.as);
      const token = await fetch(`${kipitid}/oidc/token`, {
        method: "POST",
        headers: { Authorization: basic(client), "Content-Type": "application/x-www-form-urlencoded" },
        body: new URLSearchParams({ grant_type: "refresh_token", refresh_token: s.refresh }),
      });
      const body = await token.json();
      if (!token.ok) return page(res, 200, `<h1>Trail</h1><p>kipitid answered ${escape(body.error)}.</p>`);
      const claims = JSON.parse(Buffer.from(body.id_token.split(".")[1], "base64url").toString());
      const session = b64url(Buffer.from(JSON.stringify({ ...s, idToken: body.id_token, refresh: body.refresh_token })));
      res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Set-Cookie": `rp_session=${session}; Path=/; HttpOnly` });
      return res.end(`<!doctype html><html lang="en"><title>Trail</title><body><h1>Trail</h1><p>Refreshed as ${escape(claims.name)}</p></body></html>`);
    }
    case "/api/kipitid/poke": {
      if (req.method !== "POST") break;
      pulling = pulling.then(() => pull(kipitid)).catch((e: Error) => console.error("trail sync:", e.message));
      res.writeHead(202);
      return res.end();
    }
    case "/logout": {
      const session = cookies.get("rp_session");
      const { idToken } = session ? JSON.parse(Buffer.from(session, "base64url").toString()) : { idToken: "" };
      const q = new URLSearchParams({ id_token_hint: idToken, post_logout_redirect_uri: `${RP}/` });
      return redirect(res, `${kipitid}/oidc/end_session?${q}`, ["rp_session=; Path=/; Max-Age=0"]);
    }
  }
  page(res, 404, "<h1>Not found</h1>");
}

function page(res: ServerResponse, status: number, body: string) {
  res.writeHead(status, { "Content-Type": "text/html; charset=utf-8" });
  res.end(`<!doctype html><html lang="en"><title>Trail</title><body>${body}</body></html>`);
}

function redirect(res: ServerResponse, to: string, cookies: string[]) {
  res.writeHead(302, { Location: to, "Set-Cookie": cookies });
  res.end();
}

const escape = (s: string) => s.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);
