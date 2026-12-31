import { changeName, expect, heading, PASSWORD, signIn, test, toast } from "./fixtures";
import { RP, RP_OIDC_CLIENT, RP_RESTRICTED_CLIENT } from "./rp";

test("edits the profile, kept across reloads", async ({ page, account }) => {
  const name = page.getByRole("group", { name: "Name", exact: true });
  await expect(name).toContainText(account.name);
  const saved = () => page.waitForResponse((r) => r.url().endsWith("/api/me") && r.request().method() === "PATCH" && r.ok());

  let save = saved();
  await changeName(page, `${account.name} Q`);
  await save;
  account.name = `${account.name} Q`;
  await expect(name).toContainText(account.name);

  save = saved();
  await page.getByRole("radio", { name: "lb" }).click();
  await save;
  save = saved();
  await page.getByRole("radio", { name: "Only me" }).click();
  await save;
  await expect(page.getByText("Nobody else sees your posts.")).toBeVisible();

  save = saved();
  await page.getByRole("radio", { name: "Français" }).click();
  await save;
  await expect(heading(page, "Compte")).toBeVisible();

  await page.reload();
  await expect(heading(page, "Compte")).toBeVisible();
  await expect(page.getByRole("group", { name: "Nom", exact: true })).toContainText(account.name);
  await expect(page.getByRole("radio", { name: "lb" })).toBeChecked();
  await expect(page.getByRole("radio", { name: "Moi seul" })).toBeChecked();

  await page.getByRole("radio", { name: "English" }).click();
  await expect(heading(page, "Account")).toBeVisible();
});

// The test server is a kipit world (it has a kipit app); a plain kipitid's state, which journey_sync_test.go checks on
// the real server, is the same answer with world off.
test("shows unit and visibility only in a kipit world", async ({ page, account }) => {
  await expect(page.getByRole("group", { name: "Weights" })).toBeVisible();
  await expect(page.getByRole("radio", { name: "Only me" })).toBeVisible();

  await page.route("/api/auth/state", async (route) => {
    const res = await route.fetch();
    await route.fulfill({ response: res, json: { ...(await res.json()), world: false } });
  });
  await page.reload();
  await expect(page.getByRole("group", { name: "Name", exact: true })).toContainText(account.name);
  await expect(page.getByRole("group", { name: "Language" })).toBeVisible();
  await expect(page.getByRole("group", { name: "Weights" })).toHaveCount(0);
  await expect(page.getByRole("radio", { name: "Only me" })).toHaveCount(0);
});

test("changes the password and signs in with the new one", async ({ page, account }) => {
  await page.getByRole("button", { name: "Change password" }).click();
  const dialog = page.getByRole("dialog", { name: "Change password" });
  await dialog.getByLabel("Current password").fill("not the password");
  await dialog.getByLabel("New password").fill("a brand new password");
  await dialog.getByRole("button", { name: "Change password" }).click();
  await expect(page.getByRole("alert")).toHaveText("Wrong password.");

  await dialog.getByLabel("Current password").fill(PASSWORD);
  await dialog.getByRole("button", { name: "Change password" }).click();
  await expect(dialog).toHaveCount(0);
  // Sign out may be under it on a phone.
  await toast(page, "Password changed.");
  account.password = "a brand new password";

  await page.getByRole("button", { name: "Sign out", exact: true }).click();
  await signIn(page, account.email, account.password);
  await expect(heading(page, "Account")).toBeVisible();
});

test("lists the sessions and signs the others out", async ({ page, account, guest }) => {
  await guest.goto("/account");
  await signIn(guest, account.email, PASSWORD);
  await expect(heading(guest, "Account")).toBeVisible();

  await page.reload();
  const sessions = page.getByRole("list", { name: "Where you're signed in" });
  await expect(sessions.getByRole("listitem")).toHaveCount(2);
  await expect(sessions.getByRole("listitem").first()).toContainText("This device");
  await expect(sessions.getByRole("listitem").nth(1)).toContainText("Active");

  await page.getByRole("button", { name: "Sign out the others" }).click();
  await expect(page.getByText("Your other sessions are signed out.")).toBeVisible();
  await expect(sessions.getByRole("listitem")).toHaveCount(1);

  await guest.reload();
  await expect(heading(guest, "Sign in")).toBeVisible();
});

test("groups a device's sessions and signs them out together", async ({ page, account, guest }) => {
  await guest.goto("/account");
  await signIn(guest, account.email, PASSWORD);
  await expect(heading(guest, "Account")).toBeVisible();
  for (let i = 0; i < 2; i++) {
    const res = await guest.request.post("/api/auth/login", { data: { email: account.email, password: PASSWORD } });
    expect(res.ok(), "sign in again").toBeTruthy();
  }

  await page.reload();
  const sessions = page.getByRole("list", { name: "Where you're signed in" });
  await expect(sessions.getByRole("listitem")).toHaveCount(2);
  const other = sessions.getByRole("listitem").nth(1);
  await expect(other).toContainText("3 sessions");
  await other.getByRole("button", { name: /^Sign out / }).click();
  await expect(sessions.getByRole("listitem")).toHaveCount(1);

  await guest.reload();
  await expect(heading(guest, "Sign in")).toBeVisible();
});

// An app links to its account page as /account?from=<client_id>: past the sign-in, the page links back to the page
// registered for that app, never to one the link names.
test("links back to the app that opened it", async ({ guest, account }) => {
  await guest.goto(`/account?from=${RP_OIDC_CLIENT.id}`);
  await signIn(guest, account.email, PASSWORD);
  await expect(heading(guest, "Account")).toBeVisible();
  await expect(guest).toHaveURL(`/account?from=${RP_OIDC_CLIENT.id}`);
  const back = guest.getByRole("link", { name: "Back to Gallery" });
  await expect(back).toHaveAttribute("href", `${RP}/`);
  await back.click();
  await expect(guest.getByRole("heading", { name: "Trail" })).toBeVisible();

  // An app without such a page, one that isn't, and a URL: no link.
  for (const from of [RP_RESTRICTED_CLIENT.id, "nope", RP]) {
    const answered = guest.waitForResponse((r) => r.url().includes("/api/me/back/") && r.status() === 404);
    await guest.goto(`/?from=${encodeURIComponent(from)}`);
    await answered;
    await expect(heading(guest, "Account")).toBeVisible();
    await expect(guest.getByRole("link", { name: /^Back to/ })).toHaveCount(0);
  }
});

test("the sign-out page, opened without an app, signs out of kipitid here", async ({ page, account }) => {
  await page.goto("/sign-out");
  await expect(heading(page, "Sign out of kipitid?")).toBeVisible();
  await expect(page.getByText(`You're signed in as ${account.email}.`)).toBeVisible();
  await page.getByRole("button", { name: "Sign out", exact: true }).click();
  await expect(heading(page, "Sign in")).toBeVisible();
  await page.reload();
  await expect(heading(page, "Sign in")).toBeVisible();
});

test("deletes the account", async ({ page, account }) => {
  await page.getByRole("button", { name: "Delete my account" }).click();
  const dialog = page.getByRole("dialog", { name: "Delete your account?" });
  await dialog.getByLabel("Password").fill(PASSWORD);
  await dialog.getByRole("button", { name: "Delete forever" }).click();
  await expect(heading(page, "Sign in")).toBeVisible();

  await signIn(page, account.email, PASSWORD);
  await expect(page.getByRole("alert")).toHaveText("Wrong email or password.");
});
