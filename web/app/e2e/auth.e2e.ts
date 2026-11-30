import { expect, heading, inviteLink, PASSWORD, signIn, test } from "./fixtures";

test("joins by invite, signs out and back in", async ({ page, account }) => {
  await page.getByRole("button", { name: "Sign out", exact: true }).click();
  await expect(heading(page, "Sign in")).toBeVisible();

  await signIn(page, account.email, "not the password");
  await expect(page.getByRole("alert")).toHaveText("Wrong email or password.");

  await signIn(page, account.email, PASSWORD);
  await expect(heading(page, "Account")).toBeVisible();
  await expect(page.getByRole("main").getByText(account.email)).toBeVisible();
});

test("signs up when registration is open", async ({ guest }) => {
  const email = `e2e-${crypto.randomUUID()}@e2e.test`;
  await guest.goto("/");
  await guest.getByRole("link", { name: "Create one" }).click();
  await expect(heading(guest, "Create your account")).toBeVisible();
  await guest.getByLabel("Name", { exact: true }).fill("Cy");
  await guest.getByLabel("Username").fill(`cy${email.slice(4, 12)}`);
  await guest.getByLabel("Email").fill(email);
  await guest.getByLabel("Password").fill("short");
  await guest.getByRole("button", { name: "Create account" }).click();
  // The browser refuses a password under the minimum before the server sees it.
  await expect(heading(guest, "Create your account")).toBeVisible();

  await guest.getByLabel("Password").fill(PASSWORD);
  await guest.getByRole("button", { name: "Create account" }).click();
  await expect(heading(guest, "Account")).toBeVisible();
  // Not an admin: no admin page.
  await expect(guest.getByRole("link", { name: "People" })).toHaveCount(0);

  const res = await guest.request.delete("/api/me", { data: { password: PASSWORD } });
  expect(res.status()).toBe(204);
});

test("a wrong invite link says so before any form", async ({ guest }) => {
  await guest.goto("/invite#token=nope");
  await expect(heading(guest, "This invite doesn't work")).toBeVisible();
  await expect(guest.getByRole("alert")).toHaveText("This invite link is invalid, used or expired.");
  await expect(guest.getByLabel("Password")).toHaveCount(0);
  await guest.getByRole("link", { name: "Back to sign in" }).click();
  await expect(heading(guest, "Sign in")).toBeVisible();
});

test("an invite link still shows its email after a reload", async ({ guest, baseURL }) => {
  const email = `e2e-${crypto.randomUUID()}@e2e.test`;
  await guest.goto(await inviteLink(baseURL, email));
  await expect(guest.getByLabel("Email")).toHaveValue(email);
  await expect(guest).toHaveURL(/\/invite$/);
  await guest.reload();
  await expect(heading(guest, "You're invited")).toBeVisible();
  await expect(guest.getByLabel("Email")).toHaveValue(email);
});

test("a throttled invite page says why and retries, rather than calling the invite bad", async ({ guest, baseURL }) => {
  const email = `e2e-${crypto.randomUUID()}@e2e.test`;
  const link = await inviteLink(baseURL, email);
  for (let i = 0; i < 10; i++) {
    expect((await guest.request.post("/api/invites/preview", { data: { token: `guess${i}` } })).status()).toBe(400);
  }
  await guest.goto(link);
  await expect(heading(guest, "You're invited")).toBeVisible();
  await expect(guest.getByRole("alert")).toContainText("Too many attempts: try again in a few minutes.");
  await expect(guest.getByRole("button", { name: "Try again" })).toBeVisible();
});

test("without email, a forgotten password goes through an admin", async ({ guest }) => {
  await guest.goto("/");
  await guest.getByRole("link", { name: "Forgot your password?" }).click();
  await expect(heading(guest, "Forgot your password?")).toBeVisible();
  await expect(guest.getByText("This server sends no email: ask an admin")).toBeVisible();
  await guest.getByRole("link", { name: "Back to sign in" }).click();
  await expect(heading(guest, "Sign in")).toBeVisible();
});
