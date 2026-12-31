// The demo's server: kipitid's own, built for WebAssembly (make demo), in a worker so the page stays smooth.
import wasm from "./gen/server.bin?url";
import runtime from "./gen/wasm_exec.js?url";
import type { Answer, Ask } from "./protocol";

type Handle = (method: string, url: string, headers: [string, string][], body: Uint8Array) => Promise<Answer>;
type Go = { env: Record<string, string>; importObject: WebAssembly.Imports; run(i: WebAssembly.Instance): Promise<void> };

const scope = self as unknown as { Date: DateConstructor; Go: new () => Go; kipitReady: (h: Handle) => void };

/** The worker's clock, which Go reads: behind while a made-up person does something of some days ago. */
let behind = 0;
const RealDate = Date;
scope.Date = class extends RealDate {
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

async function start(): Promise<Handle> {
  await import(/* @vite-ignore */ new URL(runtime, location.origin).href);
  const go = new scope.Go();
  go.env = {
    KIPITID_APP_URL: location.origin,
    KIPITID_SETUP_TOKEN: "demo",
    KIPITID_SECRET_KEY: secret(),
    KIPITID_CLIENTS: JSON.stringify(clients),
    KIPITID_REGISTRATION_ENABLED: "true",
    KIPITID_ADMIN_MFA: "false", // the admin pages without a second factor to set up
    // The made-up people's addresses; the visitor's is the one Go's httptest gives (cmd/kipitid/demo_js.go).
    KIPITID_REAL_IP_HEADER: "X-Real-IP",
    KIPITID_TRUSTED_PROXIES: "192.0.2.1",
  };
  // Gzipped by the build: GitHub Pages wouldn't.
  const res = await fetch(wasm);
  if (!res.ok || !res.body) throw new Error(`server.bin: ${res.status}`);
  const size = Number(res.headers.get("Content-Length"));
  let read = 0;
  const counted = new TransformStream<Uint8Array<ArrayBuffer>, Uint8Array<ArrayBuffer>>({
    transform(part, to) {
      read += part.length;
      if (size) self.postMessage(Math.min(read / size, 1));
      to.enqueue(part);
    },
  });
  const code = new Response(res.body.pipeThrough(counted).pipeThrough(new DecompressionStream("gzip")), { headers: { "Content-Type": "application/wasm" } });
  const { instance } = await WebAssembly.instantiateStreaming(code, go.importObject);
  return new Promise((resolve, reject) => {
    scope.kipitReady = resolve;
    go.run(instance).then(() => reject(new Error("the server stopped")), reject);
  });
}

const started = start();
started.then(
  () => self.postMessage("ready"),
  (err: unknown) => self.postMessage(String(err)),
);

self.onmessage = async ({ data, ports: [port] }: MessageEvent<Ask>) => {
  try {
    const handle = await started;
    behind = data.at ? RealDate.now() - data.at : 0;
    // A page's requests don't say their browser to a service worker.
    const headers: [string, string][] = data.headers.some(([k]) => k === "User-Agent") ? data.headers : [...data.headers, ["User-Agent", navigator.userAgent]];
    const answer = await handle(data.method, data.url, headers, new Uint8Array(data.body));
    port.postMessage(answer, [answer.body.buffer]);
  } catch (err) {
    console.error(err);
    port.postMessage(null);
  }
};
