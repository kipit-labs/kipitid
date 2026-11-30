import { request, type Page } from "@playwright/test";

import { expect, heading, path, test } from "./fixtures";
import { authenticator, PASSKEY_ADMIN_STATE, PASSKEY_APP } from "./passkeys";

// The passkey-only server (playwright.config.ts). Chromium only: the virtual authenticator is a Chrome DevTools
// Protocol feature, which WebKit lacks.
test.beforeEach(({ browserName }) => test.skip(browserName !== "chromium", "the virtual authenticator needs Chromium (CDP)"));

/** The admin of the passkey-only server, over its API. */
const adminAPI = () => request.newContext({ baseURL: PASSKEY_APP, storageState: PASSKEY_ADMIN_STATE });

/** Signs up on the passkey-only server (by invite, or on the sign-up page), which makes a passkey on page's device;
 * returns the email and a recovery code. */
async function signUp(page: Page, invited: boolean): Promise<{ email: string; code: string }> {
  const id = crypto.randomUUID();
  const email = `e2e-${id}@e2e.test`;
  if (invited) {
    const admin = await adminAPI();
    const { link } = await (await admin.post("/api/admin/invites", { data: { email } })).json();
    await admin.dispose();
    await page.goto(PASSKEY_APP + path(link));
  } else {
    await page.goto(`${PASSKEY_APP}/register`);
    await page.getByLabel("Email").fill(email);
  }
  await page.getByLabel("Name", { exact: true }).fill(`Ana ${id.slice(0, 8)}`);
  await page.getByLabel("Username").fill(`u${id.slice(0, 8)}`);
  await expect(page.getByLabel("Password")).toHaveCount(0);
  await page.getByRole("button", { name: "Create account" }).click();
  const dialog = page.getByRole("dialog");
  const codes = dialog.getByRole("list", { name: "Recovery codes" }).getByRole("listitem");
  await expect(codes).toHaveCount(10);
  const code = (await codes.first().textContent())!;
  await dialog.getByRole("button", { name: "I saved them" }).click();
  await expect(heading(page, "Account")).toBeVisible();
  return { email, code };
}

/** Deletes the signed-in account: its passkey passed lately confirms it. */
async function deleteMe(page: Page) {
  expect((await page.request.delete(`${PASSKEY_APP}/api/me`, { data: { password: "" } })).status()).toBe(204);
}

test("on a passkey-only server, an account is made with a passkey and signs in with it", async ({ page }) => {
  await authenticator(page);
  const { email } = await signUp(page, false);
  await expect(page.getByRole("main").getByText(email)).toBeVisible();
  await expect(page.getByRole("heading", { name: "Password", exact: true })).toHaveCount(0);

  await page.getByRole("button", { name: "Sign out", exact: true }).click();
  await expect(heading(page, "Sign in")).toBeVisible();
  await expect(page.getByLabel("Password")).toHaveCount(0);
  await page.getByRole("link", { name: "Lost your passkey?" }).click();
  await expect(page.getByText("This server sends no email: ask an admin for a link to add a new passkey.")).toBeVisible();
  await page.getByRole("link", { name: "Back to sign in" }).click();
  await page.getByRole("button", { name: "Sign in with a passkey" }).click();
  await expect(heading(page, "Account")).toBeVisible();
  await expect(page.getByRole("main").getByText(email)).toBeVisible();
  await deleteMe(page);
});

test("on a passkey-only server, an invited account's lost passkey comes back with the admin's link and a recovery code", async ({ page }) => {
  const phone = await authenticator(page);
  const { email, code } = await signUp(page, true);
  await phone.removeIt();
  await authenticator(page);
  const { id } = await (await page.request.get(`${PASSKEY_APP}/api/me`)).json();
  const admin = await adminAPI();
  const { link } = await (await admin.post(`/api/admin/users/${id}/password-link`, { data: {} })).json();
  await admin.dispose();
  await page.getByRole("button", { name: "Sign out", exact: true }).click();
  await expect(heading(page, "Sign in")).toBeVisible();

  await page.goto(PASSKEY_APP + path(link));
  await expect(heading(page, "Add a passkey")).toBeVisible();
  await expect(page.getByLabel("Password")).toHaveCount(0);
  await page.getByRole("button", { name: "Add a passkey" }).click();
  await page.getByLabel("Name").fill("New phone");
  await page.getByLabel("Code").fill(code);
  await page.getByRole("button", { name: "Add and sign in" }).click();
  await expect(heading(page, "Account")).toBeVisible();
  await expect(page.getByRole("main").getByText(email)).toBeVisible();
  await expect(page.getByRole("list", { name: "Passkeys" })).toContainText("New phone");
  await deleteMe(page);
});
