// The website's demo: the app and its server, both in this tab (@kipit-labs/kipitidy/demo-page). Reloading starts it over.
import { toast } from "sonner";
import { accountsNamespace } from "@kipit-labs/accounts";
import { type DemoServer, startDemo, takeLanguage } from "@kipit-labs/kipitidy/demo-page";

import i18n, { isLanguage, languages, setLanguage } from "@/i18n";

import { seed } from "./seed";
import type { Clock } from "./server";
import { app, follow, recipes, redeem, type Send } from "./visitor";

const base = import.meta.env.BASE_URL;

/** The requests that don't come from the app's pages: redirects to follow, and the made-up people's. */
const sendTo =
  (server: DemoServer): Send =>
  async (method, path, init) => {
    const req = new Request(new URL(path, location.origin), { method, body: init?.body });
    const type = req.headers.get("Content-Type"); // the body's own
    const headers = Object.entries({ ...(type && { "Content-Type": type }), ...init?.headers });
    const answer = await server.ask({ method, url: req.url, headers, body: await req.arrayBuffer() });
    return { ...answer, body: await new Response(answer.body).text() };
  };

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

const lang = takeLanguage();
if (isLanguage(lang)) setLanguage(lang);
// The people first: it says more than the visitor's made-up account.
if (location.pathname === base) history.replaceState(null, "", `${base}admin`);

await startDemo({
  worker: () => new Worker(new URL("./server.ts", import.meta.url), { type: "module" }),
  base,
  texts: {
    starting: i18n.t("demo.starting"),
    unsupported: i18n.t("demo.unsupported"),
    stuck: i18n.t("demo.stuck"),
    failed: (error) => i18n.t("demo.failed", { error }),
  },
  prepare: async (server, progress) => {
    const send = sendTo(server);
    followNavigations(send);
    // What can't be done here says so where it is met.
    for (const lng of languages) {
      const t = i18n.getFixedT(lng);
      const own = { passkeys: { unavailable: t("demo.passkeys") }, admin: { linkShownOnce: t("demo.link") } };
      i18n.addResourceBundle(lng, accountsNamespace, own, true, true);
      i18n.addResourceBundle(lng, "translation", { errors: { provider_unavailable: t("demo.offline") }, admin: { appsDescription: t("demo.apps") } }, true, true);
    }
    progress(0.5);
    await seed(async (at, ...request) => {
      await server.order({ at } satisfies Clock);
      return send(...request);
    });
  },
  open: () => import("../main"),
});
