import { adminAPI, expect, heading, PASSWORD, path, test } from "./fixtures";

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
