import type { Page } from "@playwright/test";

import { adminAPI, auditEntries, enrollApp, expect, heading, navLink, PASSWORD, people, signIn, test } from "./fixtures";
import { totp } from "./totp";

const signOut = async (page: Page) => {
  await page.getByRole("button", { name: "Sign out", exact: true }).click();
  await expect(heading(page, "Sign in")).toBeVisible();
};

test("turns on an authenticator app, then signs in with a code and with a recovery code", async ({ page, account }) => {
  const { secret, codes } = await enrollApp(page);
  await expect(page.getByText("On. 10 recovery codes left.")).toBeVisible();
  await signOut(page);

  await signIn(page, account.email, PASSWORD);
  await expect(heading(page, "Two-step sign-in")).toBeVisible();
  await page.getByLabel("Code", { exact: true }).fill("000000");
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(page.getByRole("alert")).toHaveText("Wrong code.");
  // The enrolment used this step's code.
  await page.getByLabel("Code", { exact: true }).fill(totp(secret, 1));
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(heading(page, "Account")).toBeVisible();

  await signOut(page);
  await signIn(page, account.email, PASSWORD);
  await page.getByLabel("Code", { exact: true }).fill(codes[0]);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(heading(page, "Account")).toBeVisible();
  await expect(page.getByText("On. 9 recovery codes left.")).toBeVisible();

  // Off again, with the password.
  await page.getByRole("button", { name: "Turn off" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("button", { name: "Lost the app? Use your password" }).click();
  await dialog.getByLabel("Password").fill(PASSWORD);
  await dialog.getByRole("button", { name: "Turn off" }).click();
  await expect(page.getByText("The authenticator app no longer signs you in.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Turn on" })).toBeVisible();
});

test("an admin without a second factor adds one before the admin pages open", async ({ member, baseURL, isMobile }) => {
  const { page, account } = member;
  const me = await (await page.request.get("/api/auth/state")).json();
  const api = await adminAPI(baseURL);
  expect((await api.put(`/api/admin/users/${me.user.id}/groups/admin`)).status()).toBe(204);
  await api.dispose();

  // Apps send their people to the account page, which says why they see no admin there.
  await page.goto("/");
  await expect(page.getByText("You're an admin without a second factor: the apps treat you as a member")).toBeVisible();

  await page.goto("/admin");
  await expect(page.getByText("Admins need a second factor")).toBeVisible();
  await expect(people(page, isMobile)).toHaveCount(0);
  await enrollApp(page);
  await expect(people(page, isMobile).filter({ hasText: account.email })).toBeVisible();
  await navLink(page, "Audit log").click();
  await expect(auditEntries(page, isMobile).filter({ hasText: account.email }).filter({ hasText: "Authenticator app added" })).toBeVisible();
});

// Chromium only: the virtual authenticator is a Chrome DevTools Protocol feature, which WebKit lacks.
test("adds a passkey, then signs in with it alone, and with it or a recovery code as the second step", async ({ page, account, browserName }) => {
  test.skip(browserName !== "chromium", "the virtual authenticator needs Chromium (CDP)");
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("WebAuthn.enable");
  await cdp.send("WebAuthn.addVirtualAuthenticator", {
    options: { protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true },
  });

  await page.getByRole("button", { name: "Add a passkey" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Name").fill("Laptop");
  await dialog.getByLabel("Password").fill(PASSWORD);
  await dialog.getByRole("button", { name: "Add a passkey" }).click();
  await expect(page.getByText("Passkey Laptop added.")).toBeVisible();
  // The account's first second factor: its recovery codes, shown once.
  const codes = dialog.getByRole("list", { name: "Recovery codes" }).getByRole("listitem");
  await expect(codes).toHaveCount(10);
  const code = await codes.first().textContent();
  await dialog.getByRole("button", { name: "I saved them" }).click();
  const passkeys = page.getByRole("list", { name: "Passkeys" });
  await expect(passkeys).toContainText("never used");
  await expect(page.getByText("10 recovery codes left, for when you lose your passkeys.")).toBeVisible();

  await signOut(page);
  await page.getByRole("button", { name: "Sign in with a passkey" }).click();
  await expect(heading(page, "Account")).toBeVisible();
  await expect(page.getByRole("main").getByText(account.email)).toBeVisible();

  await signOut(page);
  await signIn(page, account.email, PASSWORD);
  await expect(heading(page, "Two-step sign-in")).toBeVisible();
  await expect(page.getByText("Confirm it's you with your passkey, or enter one of your recovery codes.")).toBeVisible();
  await page.getByRole("button", { name: "Use a passkey" }).click();
  await expect(heading(page, "Account")).toBeVisible();

  await signOut(page);
  await signIn(page, account.email, PASSWORD);
  await page.getByLabel("Code").fill(code!);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(heading(page, "Account")).toBeVisible();
  await expect(page.getByText("9 recovery codes left, for when you lose your passkeys.")).toBeVisible();

  await page.getByRole("button", { name: "Rename Laptop" }).click();
  await page.getByRole("dialog").getByLabel("Name").fill("Work laptop");
  await page.getByRole("dialog").getByRole("button", { name: "Save" }).click();
  await expect(passkeys).toContainText("Work laptop");
  await page.getByRole("button", { name: "Remove Work laptop" }).click();
  await page.getByRole("dialog").getByLabel("Password").fill(PASSWORD);
  await page.getByRole("dialog").getByRole("button", { name: "Remove" }).click();
  await expect(page.getByText("Passkey Work laptop removed.")).toBeVisible();
  await expect(passkeys).toHaveCount(0);
});
