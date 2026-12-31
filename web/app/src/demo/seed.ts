// The demo's made-up server: its people, apps and two months of audit log. Everything is really done, by them, through
// the server's own routes, on a clock set back (server.ts): the log is what the server wrote of it.
import { accountsApi, ApiError } from "@kipit-labs/accounts";

import i18n from "@/i18n";
import type { AdminApp, AppSettings, Branding, ProviderInput } from "@/lib/api";

import { totp } from "./totp";
import { admin, authorize, type Client, follow, password, recipes, redeem, type Send } from "./visitor";

const devices = {
  mac: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.1 Safari/605.1.15",
  iphone: "Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.1 Mobile/15E148 Safari/604.1",
  android: "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Mobile Safari/537.36",
  windows: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:146.0) Gecko/20100101 Firefox/146.0",
  linux: "Mozilla/5.0 (X11; Linux x86_64; rv:146.0) Gecko/20100101 Firefox/146.0",
};

const immich = { id: "immich", redirectURI: "https://photos.example.com/auth/login", scope: "openid profile email" };

export async function seed(ask: (at: number | undefined, ...request: Parameters<Send>) => ReturnType<Send>) {
  const fr = i18n.language === "fr";
  const say = (en: string, french: string) => (fr ? french : en);
  let at: number | undefined;
  /** Sets the clock: n days ago at an hour of the day. */
  const day = (n: number, hour: number, minute = 0) => {
    const d = new Date();
    d.setDate(d.getDate() - n);
    at = d.setHours(hour, minute, 0, 0);
  };
  const later = (minutes: number) => (at! += minutes * 60_000);

  /** A browser of someone's, with its cookies. */
  const browser = (name: string, device: keyof typeof devices, ip: string) => {
    const who = { "Demo-Browser": name, "User-Agent": devices[device], "X-Real-IP": ip };
    const send: Send = (method, path, init) => ask(at, method, path, { ...init, headers: { ...who, ...init?.headers } });
    const json = async <T>(url: string, init: RequestInit): Promise<T> => {
      const type = typeof init.body === "string" ? { "Content-Type": "application/json" } : undefined;
      const res = await send(init.method ?? "GET", url, { headers: type, body: init.body ?? undefined });
      const said = res.body.length ? JSON.parse(new TextDecoder().decode(res.body)) : undefined;
      if (res.status >= 400) throw new ApiError(res.status, `${url}: ${said?.error}`, said);
      return said as T;
    };
    return { ...accountsApi(json), send, call: <T>(method: string, path: string, body?: unknown) => json<T>(`/api${path}`, { method, body: JSON.stringify(body) }) };
  };
  type Browser = ReturnType<typeof browser>;

  const secrets = new Map<string, string>();
  const email = (name: string) => `${name}@example.com`;
  const signIn = async (b: Browser, name: string) => {
    const r = await b.login({ email: email(name), password });
    if (!("id" in r)) await b.finishSignIn({ code: await totp(secrets.get(name)!, at!) });
  };
  const addSecondFactor = async (b: Browser, name: string) => {
    const { secret } = await b.beginTOTP(password);
    later(1);
    await b.enableTOTP(await totp(secret, at!));
    secrets.set(name, secret);
  };
  /** Signs in to an app the first time, allowing what it asks. */
  const allow = async (b: Browser, client: Client) => {
    const { url, verifier } = await authorize(client);
    let to = await follow(b.send, url);
    if (to.pathname === "/consent") {
      const res = await b.send("POST", "/oidc/consent", { body: new URLSearchParams({ id: to.searchParams.get("authRequest")! }) });
      to = await follow(b.send, (JSON.parse(new TextDecoder().decode(res.body)) as { redirect: string }).redirect);
    }
    const code = to.searchParams.get("code");
    if (code) await redeem(b.send, client, code, verifier);
  };
  const ids = new Map<string, string>();
  const token = (link?: string) => new URLSearchParams(new URL(link!).hash.slice(1)).get("token")!;

  // Two months ago, Nora sets her server up.
  const nora = browser("nora", "mac", "203.0.113.24");
  day(61, 19, 12);
  await nora.setup({ setupToken: "demo", email: admin, name: "Nora", username: "nora", password });
  await nora.updateMe({ language: i18n.language });
  later(6);
  const branding: Branding = { name: say("Linden House", "Maison Tilleul"), accent: "#15803d", accentDark: "#4ade80", tint: "#166534", radius: "large" };
  await nora.call("PUT", "/admin/branding", branding);
  await nora.send("PUT", "/api/admin/branding/logo", { body: await logo() });
  later(9);
  const [family, neighbours] = [say("family", "famille"), say("neighbours", "voisins")];
  await nora.call("POST", "/admin/shared-groups", { name: family });
  await nora.call("POST", "/admin/shared-groups", { name: neighbours });
  const settings = { url: "", postLogoutRedirectURIs: [], groups: [], skipConsent: false, mfa: false, restricted: false, allowedGroups: [], poke: "" };
  const add = (id: string, app: Partial<AppSettings> & { public: boolean }) => nora.call<{ client: AdminApp; secret: string }>("POST", "/admin/clients", { ...settings, id, ...app });
  const { secret } = await add("immich", { name: "Immich", url: "https://immich.app/", public: false, redirectURIs: [immich.redirectURI], restricted: true, allowedGroups: [family] });
  const photos = { ...immich, secret };
  await allow(nora, photos);

  const join = async (name: string, shown: string, b: Browser, groups: string[] = []) => {
    const { link } = await nora.createInvite(email(name), false);
    later(47);
    await b.previewInvite(token(link));
    later(1);
    const made = await b.acceptInvite({ token: token(link), name: shown, username: name, password });
    if (!("id" in made)) throw new Error(name);
    ids.set(name, made.id);
    later(12);
    for (const g of groups) await nora.setGroup(made.id, g, true);
  };
  const sam = browser("sam", "android", "203.0.113.24");
  const elif = browser("elif", "iphone", "198.51.100.8");
  const tomas = browser("tomas", "windows", "198.51.100.31");
  const maya = browser("maya", "iphone", "203.0.113.90");
  const jonas = browser("jonas", "linux", "203.0.113.151");
  const priya = browser("priya", "mac", "2001:db8:41::7");
  const hugo = browser("hugo", "android", "198.51.100.140");
  const leo = browser("leo", "windows", "203.0.113.63");
  const ines = browser("ines", "iphone", "2001:db8:9c::12");
  const amara = browser("amara", "android", "198.51.100.77");
  const viktor = browser("viktor", "windows", "192.0.2.188");

  day(60, 9, 30);
  await join("sam", "Sam", sam, [family]);
  await addSecondFactor(sam, "sam");
  await allow(sam, photos);
  day(58, 18, 5);
  await signIn(nora, "nora");
  await join("elif", "Elif", elif, [family]);
  await addSecondFactor(elif, "elif");
  await nora.setGroup(ids.get("elif")!, "admin", true);
  day(52, 12, 20);
  await signIn(nora, "nora");
  await join("tomas", "Tomás", tomas, [neighbours]);
  await join("maya", "Maya", maya, [family]);
  await allow(maya, photos);
  day(44, 20, 41);
  await signIn(nora, "nora");
  await add("recipes", { name: say("Recipes", "Recettes"), public: true, redirectURIs: [recipes.redirectURI] });
  await join("jonas", "Jonas", jonas, [neighbours]);
  await allow(jonas, recipes);
  day(37, 17, 3);
  await signIn(nora, "nora");
  const provider: ProviderInput = { name: say("The library", "La médiathèque"), issuer: "https://login.example.org", clientId: "linden-house", clientSecret: crypto.randomUUID(), policy: "link", domains: [] };
  await nora.call("POST", "/admin/providers", provider);
  await join("priya", "Priya", priya, [neighbours]);
  await addSecondFactor(priya, "priya");
  day(30, 8, 55);
  await signIn(nora, "nora");
  await join("hugo", "Hugo", hugo);
  await addSecondFactor(hugo, "hugo");
  day(26, 21, 14);
  await signIn(nora, "nora");
  await join("leo", "Leo", leo, [neighbours]);
  for (const app of ["kipitrek", "kipitspend"]) await nora.call("PUT", `/admin/clients/${app}/theme`, { on: true });
  day(21, 13, 37);
  await signIn(nora, "nora");
  await join("ines", "Inès", ines, [family]);
  await allow(ines, photos);

  // Sign-up is open too.
  const signUp = async (name: string, shown: string, b: Browser) => {
    const made = await b.register({ email: email(name), name: shown, username: name, password });
    if (!("id" in made)) throw new Error(name);
    ids.set(name, made.id);
  };
  day(18, 16, 22);
  await signUp("amara", "Amara", amara);
  await allow(amara, recipes);
  day(15, 23, 48);
  await signUp("viktor", "Viktor", viktor);

  // Their days: who comes back, on which phone or computer.
  const samDesk = browser("sam-desk", "windows", "203.0.113.24");
  const noraPhone = browser("nora-phone", "iphone", "203.0.113.24");
  const visits: [number, number, number, Browser, string][] = [
    [14, 7, 52, elif, "elif"], [13, 18, 30, tomas, "tomas"], [12, 21, 9, maya, "maya"], [11, 9, 41, priya, "priya"],
    [10, 19, 26, samDesk, "sam"], [9, 12, 2, jonas, "jonas"], [8, 20, 17, hugo, "hugo"],
  ];
  for (const [n, hour, minute, b, name] of visits) {
    day(n, hour, minute);
    await signIn(b, name);
  }

  day(7, 10, 6);
  await signIn(elif, "elif");
  const reason = say("Kept writing to people who asked them to stop.", "Écrivait encore à des gens qui lui avaient demandé d’arrêter.");
  await elif.ban(ids.get("viktor")!, reason);
  day(6, 18, 44);
  await signIn(noraPhone, "nora");
  await noraPhone.createInvite(email("zoe"), false);
  day(5, 8, 15);
  await maya.login({ email: email("maya"), password: "demopasword" }).catch(() => {});
  await signIn(maya, "maya");
  later(4);
  await maya.setUsername("maya.k");
  day(5, 19, 32);
  await signIn(ines, "ines");
  await ines.revokeOtherSessions();
  day(3, 7, 40);
  await signIn(sam, "sam");
  day(3, 20, 3);
  await signIn(leo, "leo");
  await allow(leo, photos); // not in the group: refused

  day(2, 9, 18);
  await signIn(nora, "nora");
  const link = await nora.passwordLink(ids.get("leo")!);
  later(35);
  await leo.resetPassword({ token: token(link.link), password });
  day(2, 21, 50);
  await hugo.login({ email: email("hugo"), password });
  await hugo.finishSignIn({ code: "000000" }).catch(() => {});
  await hugo.finishSignIn({ code: await totp(secrets.get("hugo")!, at!) });
  day(1, 8, 27);
  await signIn(priya, "priya");
  await allow(priya, recipes);
  day(1, 12, 36);
  await signIn(tomas, "tomas");
  day(1, 19, 5);
  await signIn(elif, "elif");
  await elif.createInvite(email("karim"), false);
  day(1, 20, 44);
  await signIn(amara, "amara");

  // Someone tries Sam's account, and locks only themselves out.
  day(1, 22, 11);
  const stranger = browser("stranger", "linux", "198.51.100.203");
  for (let i = 0; i < 6; i++) {
    await stranger.login({ email: email("sam"), password: `guess-${i}` }).catch(() => {});
    later(1);
  }
  day(1, 22, 31);
  await signIn(sam, "sam");

  // Now, the visitor: Nora, on this browser.
  at = undefined;
  await ask(at, "POST", "/api/auth/login", { headers: { "Content-Type": "application/json" }, body: JSON.stringify({ email: admin, password }) });
}

/** The made-up server's logo: a linden leaf. */
async function logo(): Promise<Blob> {
  const canvas = document.createElement("canvas");
  canvas.width = canvas.height = 256;
  const g = canvas.getContext("2d")!;
  g.fillStyle = "#15803d";
  g.beginPath();
  g.roundRect(0, 0, 256, 256, 60);
  g.fill();
  g.fillStyle = "#dcfce7";
  g.fill(new Path2D("M128 62C104 34 48 50 48 104c0 52 48 78 80 112 32-34 80-60 80-112 0-54-56-70-80-42z"));
  g.strokeStyle = "#15803d";
  g.lineWidth = 9;
  g.lineCap = "round";
  g.stroke(new Path2D("M128 92v124M128 170l-42-36M128 170l42-36M128 130l-28-25M128 130l28-25"));
  return new Promise((resolve, reject) => canvas.toBlob((b) => (b ? resolve(b) : reject(new Error("logo"))), "image/png"));
}
