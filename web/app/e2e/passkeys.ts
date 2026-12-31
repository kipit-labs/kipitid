import { chromium, expect, type Page } from "@playwright/test";

import { E2E_PORT } from "./rp";

/** A passkey-only kipitid (KIPITID_PASSWORDS=false), without email. */
export const PASSKEY_APP = `http://localhost:${E2E_PORT + 5}`;
/** Its admin's signed-in session, made by global-setup.ts. */
export const PASSKEY_ADMIN_STATE = "e2e-passkey-data/admin.json";

/** Gives page's browser a passkey device (Chromium's virtual authenticator, over CDP): removeIt takes it away, as a
 * lost phone. */
export async function authenticator(page: Page): Promise<{ removeIt: () => Promise<void> }> {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("WebAuthn.enable");
  const { authenticatorId } = await cdp.send("WebAuthn.addVirtualAuthenticator", {
    options: { protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true },
  });
  return { removeIt: async () => void (await cdp.send("WebAuthn.removeVirtualAuthenticator", { authenticatorId })) };
}

/** Makes the passkey-only server's admin in a browser, as there is no password to do it with: the setup page makes a
 * passkey, which signs in with a second factor passed. */
export async function setupPasskeyAdmin(setupToken: string) {
  const browser = await chromium.launch();
  const page = await browser.newPage({ baseURL: PASSKEY_APP });
  await authenticator(page);
  await page.goto("/");
  await page.getByLabel("Setup token").fill(setupToken);
  await page.getByLabel("Name", { exact: true }).fill("Admin");
  await page.getByLabel("Username").fill("admin.e2e");
  await page.getByLabel("Email").fill("admin@e2e.test");
  await page.getByRole("button", { name: "Create admin account" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "I saved them" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Your apps" })).toBeVisible();
  await page.context().storageState({ path: PASSKEY_ADMIN_STATE });
  await browser.close();
}
