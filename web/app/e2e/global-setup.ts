import { request, type FullConfig } from "@playwright/test";

import { SETUP_TOKEN } from "../playwright.config";
import { ADMIN, PASSWORD } from "./fixtures";
import { startRP } from "./rp";

// Creates the admin on the run's fresh database; tests get their accounts from the admin's invites. Serves the
// app that signs in through kipitid for the whole run.
export default async function globalSetup(config: FullConfig) {
  const baseURL = config.projects[0].use.baseURL!;
  const api = await request.newContext({ baseURL });
  const res = await api.post("/api/auth/setup", {
    data: { setupToken: SETUP_TOKEN, email: ADMIN, name: "Admin", password: PASSWORD },
  });
  if (!res.ok()) throw new Error(`setup: ${res.status()} ${await res.text()}`);
  await api.dispose();
  const rp = await startRP(baseURL);
  return () => new Promise<void>((resolve) => rp.close(() => resolve()));
}
