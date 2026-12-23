import { request, type FullConfig } from "@playwright/test";

import { SETUP_TOKEN } from "../playwright.config";
import { startBucket } from "./bucket";
import { ADMIN, ADMIN_STATE, PASSWORD } from "./fixtures";
import { startIdP } from "./idp";
import { MAIL_APP, startMail } from "./mail";
import { setupPasskeyAdmin } from "./passkeys";
import { startRP } from "./rp";
import { totp } from "./totp";

// Creates the admin on the run's fresh database, with an authenticator app as admins must, and signs them in with
// password and code; tests share that session (ADMIN_STATE) and get their accounts from the admin's invites. Serves
// the app that signs in through kipitid, the provider kipitid signs people in through, the mail server and the
// pictures' bucket, for the whole run.
// shortcut: admin pages need the second factor within 15 minutes, so a run longer than that fails its admin tests;
// sign the admin in per test (each with a code of its own step) if runs get that long.
export default async function globalSetup(config: FullConfig) {
  const baseURL = config.projects[0].use.baseURL!;
  const api = await request.newContext({ baseURL });
  const ok = async (what: string, res: Promise<import("@playwright/test").APIResponse>) => {
    const r = await res;
    if (!r.ok()) throw new Error(`${what}: ${r.status()} ${await r.text()}`);
    return r;
  };
  await ok("setup", api.post("/api/auth/setup", { data: { setupToken: SETUP_TOKEN, email: ADMIN, name: "Admin", username: "admin.e2e", password: PASSWORD } }));
  const { secret } = await (await ok("totp", api.post("/api/me/totp", { data: { password: PASSWORD } }))).json();
  await ok("enable totp", api.put("/api/me/totp", { data: { code: totp(secret) } }));
  await ok("logout", api.post("/api/auth/logout"));
  await ok("login", api.post("/api/auth/login", { data: { email: ADMIN, password: PASSWORD } }));
  // The enrolment used this step's code.
  await ok("second step", api.post("/api/auth/mfa", { data: { code: totp(secret, 1) } }));
  await api.storageState({ path: ADMIN_STATE });
  await api.dispose();
  // Registration opens once an admin exists.
  const mailing = await request.newContext({ baseURL: MAIL_APP });
  await ok("setup, sending email", mailing.post("/api/auth/setup", { data: { setupToken: SETUP_TOKEN, email: ADMIN, name: "Admin", username: "admin.e2e", password: PASSWORD } }));
  await mailing.dispose();
  await setupPasskeyAdmin(SETUP_TOKEN);
  const servers = [await startRP(baseURL), await startIdP(), await startMail(), await startBucket()];
  return () => Promise.all(servers.map((s) => new Promise<void>((resolve) => s.close(() => resolve()))));
}
