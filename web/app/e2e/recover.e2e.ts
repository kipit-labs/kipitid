import { execFileSync } from "node:child_process";

import { adminAPI, enrollApp, expect, heading, navLink, PASSWORD, path, test } from "./fixtures";

// Chromium only: the virtual authenticator is a Chrome DevTools Protocol feature, which WebKit lacks.
test("a lost passkey: the reset link adds a new one once a recovery code passes", async ({ page, account, baseURL, browserName }) => {
  test.skip(browserName !== "chromium", "the virtual authenticator needs Chromium (CDP)");
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("WebAuthn.enable");
  const options = { protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true } as const;
  const { authenticatorId: lost } = await cdp.send("WebAuthn.addVirtualAuthenticator", { options });

  await page.getByRole("button", { name: "Add a passkey" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Name").fill("Phone");
  await dialog.getByLabel("Password").fill(PASSWORD);
  await dialog.getByRole("button", { name: "Add a passkey" }).click();
  const code = await dialog.getByRole("list", { name: "Recovery codes" }).getByRole("listitem").first().textContent();
  await dialog.getByRole("button", { name: "I saved them" }).click();

  // The phone is gone; a new device asks for a link (here an admin's, as without email).
  await cdp.send("WebAuthn.removeVirtualAuthenticator", { authenticatorId: lost });
  await cdp.send("WebAuthn.addVirtualAuthenticator", { options });
  const { id } = await (await page.request.get("/api/me")).json();
  const admin = await adminAPI(baseURL);
  const { link } = await (await admin.post(`/api/admin/users/${id}/password-link`, { data: {} })).json();
  await admin.dispose();
  await page.getByRole("button", { name: "Sign out", exact: true }).click();
  await expect(heading(page, "Sign in")).toBeVisible();

  await page.goto(path(link));
  await page.getByRole("button", { name: "Lost your passkey? Add a new one" }).click();
  await expect(heading(page, "Add a passkey")).toBeVisible();
  await page.getByLabel("Name").fill("New phone");
  await page.getByLabel("Code").fill("aaaa-aaaa-aaaa-aaaa");
  await page.getByRole("button", { name: "Add and sign in" }).click();
  await expect(page.getByRole("alert")).toHaveText("Wrong code.");
  await page.getByLabel("Code").fill(code!);
  await page.getByRole("button", { name: "Add and sign in" }).click();
  await expect(heading(page, "Account")).toBeVisible();
  await expect(page.getByRole("main").getByText(account.email)).toBeVisible();
  await expect(page.getByRole("list", { name: "Passkeys" })).toContainText("New phone");
});

test("the reset link adds a first passkey to an account without a second factor, with its recovery codes", async ({ page, account, baseURL, browserName }) => {
  test.skip(browserName !== "chromium", "the virtual authenticator needs Chromium (CDP)");
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("WebAuthn.enable");
  await cdp.send("WebAuthn.addVirtualAuthenticator", {
    options: { protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true },
  });
  const { id } = await (await page.request.get("/api/me")).json();
  const admin = await adminAPI(baseURL);
  const { link } = await (await admin.post(`/api/admin/users/${id}/password-link`, { data: {} })).json();
  await admin.dispose();
  await page.getByRole("button", { name: "Sign out", exact: true }).click();
  await expect(heading(page, "Sign in")).toBeVisible();

  await page.goto(path(link));
  await page.getByRole("button", { name: "Lost your passkey? Add a new one" }).click();
  await expect(page.getByLabel("Code")).toHaveCount(0);
  await page.getByLabel("Name").fill("Laptop");
  await page.getByRole("button", { name: "Add and sign in" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("list", { name: "Recovery codes" }).getByRole("listitem")).toHaveCount(10);
  await dialog.getByRole("button", { name: "I saved them" }).click();
  await expect(heading(page, "Account")).toBeVisible();
  await expect(page.getByRole("main").getByText(account.email)).toBeVisible();
  await expect(page.getByRole("list", { name: "Passkeys" })).toContainText("Laptop");
});

// Ana lost every second factor. Without email the admin can't send her a recovery link: the operator prints one on
// the server, where a new password signs her in without the authenticator app she lost.
test("a recovery link from the server removes every second factor", async ({ admin, member, guest, baseURL }) => {
  const { account } = member;
  await enrollApp(member.page);
  await navLink(admin, "People").click();
  await admin.getByRole("button", { name: `Actions for ${account.name}` }).click();
  await admin.getByRole("menuitem", { name: "Recovery link" }).click();
  await admin.getByRole("dialog", { name: `Email ${account.name} a recovery link?` }).getByRole("button", { name: "Email them the link" }).click();
  await expect(admin.getByText("This server sends no email: run kipitid recovery-link <email> on the server.")).toBeVisible();

  const out = execFileSync("../../bin/kipitid", ["recovery-link", account.email], {
    env: { ...process.env, KIPITID_DATA_DIR: "e2e-data", KIPITID_APP_URL: baseURL, KIPITID_SMTP_HOST: "" },
  }).toString();
  await guest.goto(path(out.split("\n")[0]));
  await guest.getByLabel("New password").fill("a password from the server");
  await guest.getByRole("button", { name: "Save and sign in" }).click();
  await expect(heading(guest, "Account")).toBeVisible();
  account.password = "a password from the server";
  await expect(guest.getByRole("button", { name: "Turn on" })).toBeVisible();
});
