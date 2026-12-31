// The demo's server: kipitid's own, built for WebAssembly (make demo), in a worker so the page stays smooth.
import { answerPage, compile, type DemoHandle, startServer } from "@kipit-labs/kipitidy/demo-worker";

import program from "./gen/server.bin?url";
import runtime from "./gen/wasm_exec.js?url";

/** Sets the server's clock: when it is, for the past of the made-up people, or now, without. */
export type Clock = { at?: number };

/** The worker's clock, which Go reads: behind while a made-up person does something of some days ago. */
let behind = 0;
const RealDate = Date;
self.Date = class extends RealDate {
  constructor(...args: [] | [number]) {
    super(args[0] ?? RealDate.now() - behind);
  }
  static now = () => RealDate.now() - behind;
} as DateConstructor;

/** 32 random bytes in hex: secrets made anew on each visit. */
const secret = () => Array.from(crypto.getRandomValues(new Uint8Array(32)), (b) => b.toString(16).padStart(2, "0")).join("");

/** The kipit apps of the made-up server, set as a hoster sets them. */
const clients = Object.entries({ kipitrek: "trek", kipitfit: "fit", kipitchat: "chat", kipitspend: "spend" }).map(([id, host]) => ({
  id,
  name: id,
  profile: "kipit",
  url: `https://kipit-labs.github.io/${id}/`,
  secrets: [secret()],
  redirectURIs: [`https://${host}.example.com/api/auth/oidc/callback`],
}));

const env = {
  KIPITID_APP_URL: location.origin,
  KIPITID_SETUP_TOKEN: "demo",
  KIPITID_SECRET_KEY: secret(),
  KIPITID_CLIENTS: JSON.stringify(clients),
  KIPITID_REGISTRATION_ENABLED: "true",
  KIPITID_ADMIN_MFA: "false", // the admin pages without a second factor to set up
  // The made-up people's addresses; the visitor's is the one Go's httptest gives.
  KIPITID_REAL_IP_HEADER: "X-Real-IP",
  KIPITID_TRUSTED_PROXIES: "192.0.2.1",
};
const started = startServer({ program: compile(program), runtime, env }).then(
  ([handle]): DemoHandle =>
    // A page's requests don't say their browser to a service worker.
    (method, url, headers, body) => handle(method, url, headers.some(([k]) => k === "User-Agent") ? headers : [...headers, ["User-Agent", navigator.userAgent]], body),
);
answerPage(started, ({ at }: Clock) => {
  behind = at ? RealDate.now() - at : 0;
});
