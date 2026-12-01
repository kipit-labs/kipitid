import type { Page } from "@playwright/test";

import { adminAPI, expect, heading, navLink, PASSWORD, path, test } from "./fixtures";
import { addProvider, IDP_CLIENT, issuer } from "./idp";
import { RP } from "./rp";

/** Signs in at the provider, whose page the browser is on. */
async function atProvider(page: Page, email: string, { name = "", verified = true } = {}) {
  await expect(heading(page, "Provider")).toBeVisible();
  await page.getByLabel("Email", { exact: true }).fill(email);
  await page.getByLabel("Full name").fill(name);
  await page.getByLabel("Email verified").setChecked(verified);
  await page.getByRole("button", { name: "Continue" }).click();
}

test("a member links a provider from the account page, then signs in with it", async ({ page, account, baseURL }) => {
  const idp = await addProvider(baseURL, "link");
  const email = `e2e-${crypto.randomUUID()}@idp.test`;
  try {
    await page.reload();
    await page.getByRole("button", { name: `Link ${idp.name}` }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Password").fill(PASSWORD);
    await dialog.getByRole("button", { name: "Continue" }).click();
    await atProvider(page, email);
    await expect(page.getByRole("list", { name: "Sign-in providers" })).toContainText(`${idp.name}${email}`);

    await page.getByRole("button", { name: "Sign out", exact: true }).click();
    await page.getByRole("button", { name: `Continue with ${idp.name}` }).click();
    await atProvider(page, email);
    await expect(heading(page, "Account")).toBeVisible();
    await expect(page.getByRole("main").getByText(account.email)).toBeVisible();
  } finally {
    await idp.remove();
  }
});

test("a provider that creates accounts signs someone new in to an app, from a verified email only, and again when it asks", async ({ page, baseURL }) => {
  const idp = await addProvider(baseURL, "create");
  const email = `e2e-${crypto.randomUUID()}@idp.test`;
  try {
    await page.goto(RP);
    await page.getByRole("link", { name: "Sign in with kipitid" }).click();
    await page.getByRole("button", { name: `Continue with ${idp.name}` }).click();
    await atProvider(page, email, { verified: false });
    await expect(page.getByRole("alert")).toHaveText("The provider didn't confirm your email address.");
    await expect(page).not.toHaveURL(/external_error/);

    await page.getByRole("button", { name: `Continue with ${idp.name}` }).click();
    await atProvider(page, email, { name: "Zoé" });
    await expect(page.getByText(`Signed in as Zoé (${email})`)).toBeVisible();

    // The app asks for a fresh sign-in: kipitid has the provider ask again.
    await page.goto(`${RP}/login?prompt=login`);
    await page.getByRole("button", { name: `Continue with ${idp.name}` }).click();
    await atProvider(page, email, { name: "Zoé" });
    await expect(page.getByText(`Signed in as Zoé (${email})`)).toBeVisible();
    await page.goto("/");
    await expect(page.getByRole("list", { name: "Sign-in providers" })).toContainText(idp.name);

    // Without a password, deleting the account asks for a fresh sign-in at the provider first.
    const remove = async () => {
      await page.getByRole("button", { name: "Delete my account" }).click();
      await page.getByRole("dialog").getByRole("button", { name: "Delete forever" }).click();
    };
    await remove();
    await expect(page.getByRole("dialog").getByRole("alert")).toHaveText("Confirm it's you first: sign in again at one of your providers.");
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: `Confirm with ${idp.name}` }).click();
    await atProvider(page, email, { name: "Zoé" });
    await remove();
    await expect(page.getByRole("button", { name: `Continue with ${idp.name}` })).toBeVisible();
  } finally {
    await removePasswordless(page, baseURL);
    await idp.remove();
  }
});

/** Deletes the account signed in on page, if the test didn't get to: it has no password, so the admin's password
 * link gives it one first. */
async function removePasswordless(page: Page, baseURL: string | undefined) {
  const me = await page.request.get("/api/me");
  if (!me.ok()) return;
  const { id } = await me.json();
  const admin = await adminAPI(baseURL);
  const { link } = await (await admin.post(`/api/admin/users/${id}/password-link`, { data: {} })).json();
  await admin.dispose();
  const token = new URLSearchParams(new URL(link).hash.slice(1)).get("token");
  expect((await page.request.post("/api/auth/password/reset", { data: { token, password: PASSWORD } })).ok(), path(link)).toBeTruthy();
  expect((await page.request.delete("/api/me", { data: { password: PASSWORD } })).status()).toBe(204);
}

test("an admin adds a provider, shown on the sign-in page, turns its sign-in off and on, and removes it", async ({ admin, guest }) => {
  const name = `IdP ${crypto.randomUUID().slice(0, 6)}`;
  await admin.goto("/admin");
  await navLink(admin, "Providers").click();
  await admin.getByRole("button", { name: "Add a provider" }).click();
  // Each known provider has its own guide; Other is any OpenID Connect provider.
  await admin.getByRole("button", { name: /^Google/ }).click();
  await expect(admin.getByRole("heading", { name: "Connect Google" })).toBeVisible();
  await expect(admin.getByLabel("Issuer URL")).toHaveCount(0);
  await admin.getByRole("button", { name: "How do I set up Google?" }).click();
  await expect(admin.getByRole("link", { name: "Open credentials" })).toHaveAttribute("href", "https://console.cloud.google.com/apis/credentials");
  await admin.getByRole("button", { name: "Back" }).click();
  await admin.getByRole("button", { name: /^Other/ }).click();
  await expect(admin.getByRole("dialog").getByText("/api/auth/external/callback").first()).toBeVisible();
  await admin.getByLabel("Name on the button").fill(name);
  await admin.getByLabel("Issuer URL").fill(issuer());
  await admin.getByLabel("Client ID").fill(IDP_CLIENT.id);
  await admin.getByLabel("Client secret").fill(IDP_CLIENT.secret);
  await admin.getByRole("radio", { name: "Creates accounts" }).click();
  await admin.getByLabel("Email domains").fill("idp.test, example.com");
  await admin.getByRole("button", { name: "Add the provider" }).click();
  await expect(admin.getByRole("list", { name: "Sign-in providers" })).toContainText(`${name}`);
  await expect(admin.getByRole("list", { name: "Sign-in providers" })).toContainText("Creates accounts for idp.test, example.com");

  await guest.goto("/");
  await expect(guest.getByRole("button", { name: `Continue with ${name}` })).toBeVisible();

  const signIn = admin.getByRole("switch", { name: `Sign-in through ${name}` });
  await signIn.click();
  await expect(signIn).not.toBeChecked();
  await expect(admin.getByRole("list", { name: "Sign-in providers" })).toContainText("Sign-in off: links stay");
  await guest.reload();
  await expect(heading(guest, "Sign in")).toBeVisible();
  await expect(guest.getByRole("button", { name: `Continue with ${name}` })).toBeHidden();
  await signIn.click();
  await expect(signIn).toBeChecked();
  await guest.reload();
  await expect(guest.getByRole("button", { name: `Continue with ${name}` })).toBeVisible();

  await admin.getByRole("button", { name: `Remove ${name}` }).click();
  await admin.getByRole("alertdialog").getByRole("button", { name: "Remove" }).click();
  await expect(admin.getByText(`${name} removed.`)).toBeVisible();
  await guest.reload();
  await expect(heading(guest, "Sign in")).toBeVisible();
  await expect(guest.getByRole("button", { name: `Continue with ${name}` })).toBeHidden();
});
