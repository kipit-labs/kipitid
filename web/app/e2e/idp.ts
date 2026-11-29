import { createHash, generateKeyPairSync, randomBytes, sign } from "node:crypto";
import { createServer, type IncomingMessage, type Server, type ServerResponse } from "node:http";

import { adminAPI, expect } from "./fixtures";
import { E2E_PORT } from "./rp";

// kipitid, the app, then this provider.
const IDP_PORT = E2E_PORT + 2;

const IDP = `http://localhost:${IDP_PORT}`;
/** kipitid as the provider knows it. */
export const IDP_CLIENT = { id: "kipitid", secret: "e2e-idp-secret-0123456789abcdef" };

/** An issuer of its own for a test: every path under the server is a provider, so tests add theirs apart. */
export const issuer = () => `${IDP}/${randomBytes(6).toString("hex")}`;

/** Has the admin add a provider of its own issuer, named uniquely, and returns it with its removal. */
export async function addProvider(baseURL: string | undefined, policy: "link" | "create", domains: string[] = []) {
  const name = `IdP ${randomBytes(3).toString("hex")}`;
  const api = await adminAPI(baseURL);
  const res = await api.post("/api/admin/providers", {
    data: { name, issuer: issuer(), clientId: IDP_CLIENT.id, clientSecret: IDP_CLIENT.secret, policy, domains },
  });
  expect(res.status(), `add ${name}: ${await res.text()}`).toBe(201);
  const { id } = await res.json();
  return {
    name,
    remove: async () => {
      expect((await api.delete(`/api/admin/providers/${id}`)).status(), `remove ${name}`).toBe(204);
      await api.dispose();
    },
  };
}

const b64url = (b: Buffer | string) => Buffer.from(b).toString("base64url");
const { privateKey, publicKey } = generateKeyPairSync("rsa", { modulusLength: 2048 });
const jwk = { ...publicKey.export({ format: "jwk" }), kid: "e2e", alg: "RS256", use: "sig" };

type Grant = { sub: string; email: string; name: string; verified: boolean; redirect: string; challenge: string; nonce: string; authTime: number };
const codes = new Map<string, Grant>();

/** The provider people sign in to kipitid through: an OpenID Connect provider (code flow, PKCE S256, the issuer in
 * the response) whose sign-in page takes any email, the subject derived from it, and says whether it is verified. */
export function startIdP(): Promise<Server> {
  const server = createServer((req, res) => {
    handle(req, res).catch((e: Error) => page(res, 500, `<p>Error: ${escape(e.message)}</p>`));
  });
  return new Promise((resolve) => server.listen(IDP_PORT, () => resolve(server)));
}

async function handle(req: IncomingMessage, res: ServerResponse) {
  const url = new URL(req.url ?? "/", IDP);
  const [, tenant, ...rest] = url.pathname.split("/");
  const iss = `${IDP}/${tenant}`;
  const body = req.method === "POST" ? new URLSearchParams(await read(req)) : new URLSearchParams();
  switch (`${req.method} /${rest.join("/")}`) {
    case "GET /.well-known/openid-configuration":
      return json(res, 200, {
        issuer: iss,
        authorization_endpoint: `${iss}/authorize`,
        token_endpoint: `${iss}/token`,
        jwks_uri: `${iss}/keys`,
        response_types_supported: ["code"],
        subject_types_supported: ["public"],
        id_token_signing_alg_values_supported: ["RS256"],
        code_challenge_methods_supported: ["S256"],
        authorization_response_iss_parameter_supported: true,
      });
    case "GET /keys":
      return json(res, 200, { keys: [jwk] });
    case "GET /authorize": {
      const q = url.searchParams;
      if (q.get("client_id") !== IDP_CLIENT.id || q.get("response_type") !== "code" || q.get("code_challenge_method") !== "S256" || !q.get("state"))
        return page(res, 400, "<p>Bad authorization request</p>");
      const hidden = ["redirect_uri", "state", "nonce", "code_challenge"]
        .map((k) => `<input type="hidden" name="${k}" value="${escape(q.get(k) ?? "")}">`)
        .join("");
      return page(
        res,
        200,
        `<h1>Provider</h1><form method="post" action="${iss}/authorize">${hidden}
<label>Email <input name="email" type="email" required></label>
<label>Full name <input name="name"></label>
<label><input name="verified" type="checkbox" checked> Email verified</label>
<button>Continue</button></form>`,
      );
    }
    case "POST /authorize": {
      const code = b64url(randomBytes(24));
      const email = body.get("email") ?? "";
      codes.set(code, {
        sub: `sub-${email}`,
        email,
        name: body.get("name") ?? "",
        verified: body.has("verified"),
        redirect: body.get("redirect_uri") ?? "",
        challenge: body.get("code_challenge") ?? "",
        nonce: body.get("nonce") ?? "",
        authTime: Math.floor(Date.now() / 1000),
      });
      const back = new URL(body.get("redirect_uri") ?? "");
      back.search = new URLSearchParams({ code, state: body.get("state") ?? "", iss }).toString();
      res.writeHead(302, { Location: back.toString() });
      return res.end();
    }
    case "POST /token": {
      const auth = req.headers.authorization?.replace(/^Basic /, "");
      const [id, secret] = auth
        ? Buffer.from(auth, "base64").toString().split(":").map(decodeURIComponent)
        : [body.get("client_id"), body.get("client_secret")];
      if (id !== IDP_CLIENT.id || secret !== IDP_CLIENT.secret)
        return json(res, 401, { error: "invalid_client" });
      const g = codes.get(body.get("code") ?? "");
      codes.delete(body.get("code") ?? "");
      const verifier = createHash("sha256").update(body.get("code_verifier") ?? "").digest("base64url");
      if (!g || body.get("redirect_uri") !== g.redirect || verifier !== g.challenge) return json(res, 400, { error: "invalid_grant" });
      const now = Math.floor(Date.now() / 1000);
      const claims = { iss, sub: g.sub, aud: IDP_CLIENT.id, iat: now, exp: now + 600, nonce: g.nonce, auth_time: g.authTime,
        email: g.email, email_verified: g.verified, name: g.name };
      const signed = `${b64url(JSON.stringify({ alg: "RS256", kid: "e2e", typ: "JWT" }))}.${b64url(JSON.stringify(claims))}`;
      const idToken = `${signed}.${b64url(sign("sha256", Buffer.from(signed), privateKey))}`;
      return json(res, 200, { access_token: b64url(randomBytes(24)), token_type: "Bearer", expires_in: 600, id_token: idToken });
    }
  }
  page(res, 404, "<p>Not found</p>");
}

const read = (req: IncomingMessage) =>
  new Promise<string>((resolve, reject) => {
    let s = "";
    req.on("data", (c) => (s += c));
    req.on("end", () => resolve(s));
    req.on("error", reject);
  });

function json(res: ServerResponse, status: number, v: unknown) {
  res.writeHead(status, { "Content-Type": "application/json" });
  res.end(JSON.stringify(v));
}

function page(res: ServerResponse, status: number, body: string) {
  res.writeHead(status, { "Content-Type": "text/html; charset=utf-8" });
  res.end(`<!doctype html><html lang="en"><title>Provider</title><body>${body}</body></html>`);
}

const escape = (s: string) => s.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);
