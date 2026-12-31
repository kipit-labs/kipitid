// The website's demo: the app and its server, both in this tab. Reloading starts it over.
import { toast } from "sonner";
import { accountsNamespace } from "@kipit-labs/accounts";

import i18n, { isLanguage, languages, setLanguage } from "@/i18n";

import type { Answer, Ask } from "./protocol";
import { seed } from "./seed";
import { app, follow, recipes, redeem, type Send } from "./visitor";

const base = import.meta.env.BASE_URL;

/** Waits for the service worker to take this page's requests. */
async function control() {
  await navigator.serviceWorker.register(`${base}demo-sw.js`, { scope: base });
  if (navigator.serviceWorker.controller) return;
  const taken = new Promise((resolve) => navigator.serviceWorker.addEventListener("controllerchange", resolve, { once: true }));
  await navigator.serviceWorker.ready;
  // A page reloaded past its cache is never taken: reloaded once more, it is.
  await Promise.race([taken, new Promise((resolve) => setTimeout(resolve, 1000))]);
  if (!navigator.serviceWorker.controller) {
    location.reload();
    await new Promise(() => {});
  }
}

/** The server's own pages (/oidc/…) redirect the browser, which would leave the demo: their redirects are followed
 * here, to one of the web app's pages or back to the made-up app. */
function followNavigations(send: Send) {
  if (!("navigation" in window)) return; // visitor.ts's canOpenApp
  const visit = async (url: string) => {
    let to = await follow(send, url);
    if (to.href.startsWith(recipes.redirectURI)) {
      const code = to.searchParams.get("code");
      app.user = code ? await redeem(send, recipes, code, app.verifier) : undefined;
      app.refused = !code;
      to = new URL("/recipes", location.origin);
    }
    history.pushState(null, "", base + to.pathname.slice(1) + to.search);
    dispatchEvent(new PopStateEvent("popstate")); // the router reads the address again
  };
  window.navigation.addEventListener("navigate", (e) => {
    const url = new URL(e.destination.url);
    if ((url.origin === location.origin && url.pathname.startsWith("/oidc/")) || url.href.startsWith(recipes.redirectURI)) {
      e.preventDefault();
      visit(url.href).catch((err: Error) => toast.error(err.message));
    } else if (url.origin === "https://login.example.org") {
      e.preventDefault();
      toast.info(i18n.t("demo.provider"));
    }
  });
}

async function start() {
  if (!("serviceWorker" in navigator)) throw new Error(i18n.t("demo.unsupported"));
  const server = new Worker(new URL("./server.ts", import.meta.url), { type: "module" });
  const ready = new Promise<void>((resolve, reject) => {
    server.onmessage = ({ data }: MessageEvent<number | string>) => {
      if (typeof data === "number") bar.value = data * 0.85; // the rest is for starting it and its data
      else if (data === "ready") resolve();
      else reject(new Error(data));
    };
    server.onerror = (e) => reject(new Error(e.message));
  });
  await ready;
  // Only now: a page left while it registers its service worker can leave WebKit installing it until the browser is quit.
  await Promise.race([control(), new Promise((_, reject) => setTimeout(() => reject(new Error(i18n.t("demo.stuck"))), 10_000))]);
  navigator.serviceWorker.addEventListener("message", (e: MessageEvent<Ask>) => server.postMessage(e.data, [e.ports[0], e.data.body]));
  navigator.serviceWorker.startMessages();
  /** The requests that don't come from the app's pages: redirects to follow, and the made-up people's. */
  const send = async (at: number | undefined, ...[method, path, init]: Parameters<Send>) => {
    const req = new Request(new URL(path, location.origin), { method, body: init?.body });
    const type = req.headers.get("Content-Type"); // the body's own
    const headers = Object.entries({ ...(type && { "Content-Type": type }), ...init?.headers });
    const body = await req.arrayBuffer();
    const { port1, port2 } = new MessageChannel();
    const answered = new Promise<Answer | null>((resolve) => (port1.onmessage = (m) => resolve(m.data)));
    server.postMessage({ method, url: req.url, headers, body, at } satisfies Ask, [port2, body]);
    const answer = await answered;
    if (!answer) throw new Error(`${method} ${path}`);
    return answer;
  };
  followNavigations((...ask) => send(undefined, ...ask));
  Reflect.deleteProperty(window, "PublicKeyCredential"); // no passkeys: one would outlive its account
  // What can't be done here says so where it is met.
  for (const lng of languages) {
    const t = i18n.getFixedT(lng);
    const own = { passkeys: { unavailable: t("demo.passkeys") }, admin: { linkShownOnce: t("demo.link") } };
    i18n.addResourceBundle(lng, accountsNamespace, own, true, true);
    i18n.addResourceBundle(lng, "translation", { errors: { provider_unavailable: t("demo.offline") }, admin: { appsDescription: t("demo.apps") } }, true, true);
  }
  bar.value = 0.92;
  await seed(send);
}

// The website's page says its language.
const lang = new URLSearchParams(location.search).get("lang");
if (isLanguage(lang)) {
  setLanguage(lang);
  history.replaceState(null, "", location.pathname);
}
// The people first: it says more than the visitor's made-up account.
if (location.pathname === base) history.replaceState(null, "", `${base}admin`);

// start.html's, which the app takes the place of.
const status = document.querySelector<HTMLElement>(".start p")!;
const bar = document.querySelector<HTMLProgressElement>(".start progress")!;
status.textContent = i18n.t("demo.starting");
bar.setAttribute("aria-label", i18n.t("demo.starting"));
try {
  await start();
  bar.value = 1;
  await import("../main");
} catch (err) {
  console.error(err);
  bar.remove();
  status.textContent = i18n.t("demo.failed", { error: err instanceof Error ? err.message : String(err) });
}
