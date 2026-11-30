import { expect, heading, PASSWORD, signIn, test } from "./fixtures";
import { RP } from "./rp";

const trail = (page: import("@playwright/test").Page) => page.getByRole("heading", { name: "Trail", exact: true });

test("an app signs in through kipitid with no consent screen, and signing out of it signs out of kipitid", async ({ page, account }) => {
  await page.goto(RP);
  await page.getByRole("link", { name: "Sign in with kipitid" }).click();
  await expect(page.getByText(`Signed in as ${account.name} (${account.email})`)).toBeVisible();

  await page.getByRole("link", { name: "Sign out" }).click();
  await expect(trail(page)).toBeVisible();
  await expect(page.getByText("Signed out of Trail.")).toBeVisible();
  await page.goto("/");
  await expect(heading(page, "Sign in")).toBeVisible();
});

test("signing out of kipitid on one device signs that device out of the app, not the others", async ({ page, account, guest }) => {
  const signedIn = (p: typeof page) => p.getByText(`Signed in as ${account.name} (${account.email})`);
  await page.goto(RP);
  await page.getByRole("link", { name: "Sign in with kipitid" }).click();
  await expect(signedIn(page)).toBeVisible();
  await guest.goto(RP);
  await guest.getByRole("link", { name: "Sign in with kipitid" }).click();
  await signIn(guest, account.email, PASSWORD);
  await expect(signedIn(guest)).toBeVisible();

  await page.goto("/");
  await page.getByRole("button", { name: "Sign out", exact: true }).click();
  await expect(heading(page, "Sign in")).toBeVisible();
  // kipitid pokes the app, which pulls the sign-out in the background: reload until it shows.
  await expect(async () => {
    await page.goto(RP);
    await expect(page.getByText("Signed out of Trail.")).toBeVisible({ timeout: 1000 });
  }).toPass();
  await guest.goto(RP);
  await expect(signedIn(guest)).toBeVisible();
});

test("an app sends a signed-out person to kipitid's sign-in, and gets them back", async ({ page, account }) => {
  await page.getByRole("button", { name: "Sign out", exact: true }).click();
  await expect(heading(page, "Sign in")).toBeVisible();

  await page.goto(RP);
  await page.getByRole("link", { name: "Sign in with kipitid" }).click();
  await expect(heading(page, "Sign in")).toBeVisible();
  await signIn(page, account.email, "not the password");
  await expect(page.getByRole("alert")).toHaveText("Wrong email or password.");
  await signIn(page, account.email, PASSWORD);
  await expect(page.getByText(`Signed in as ${account.name} (${account.email})`)).toBeVisible();
});

test("an app's sign-out with an old ID token asks first", async ({ page, account }) => {
  await page.goto(RP);
  await page.getByRole("link", { name: "Sign in with kipitid" }).click();
  await expect(page.getByText(`Signed in as ${account.name} (${account.email})`)).toBeVisible();
  // kipitid sends an expired ID token here; the page asks the same of a fresh one.
  const session = (await page.context().cookies(RP)).find((c) => c.name === "rp_session")!.value;
  const { idToken } = JSON.parse(Buffer.from(session, "base64url").toString());
  const signOut = `/sign-out?${new URLSearchParams({ id_token_hint: idToken, post_logout_redirect_uri: `${RP}/` })}`;

  await page.goto(signOut);
  await expect(heading(page, "Sign out of kipitid?")).toBeVisible();
  await page.getByRole("button", { name: "Stay signed in" }).click();
  await expect(page).toHaveURL("/");
  await expect(page.getByRole("button", { name: "Sign out", exact: true })).toBeVisible();

  await page.goto(signOut);
  await page.getByRole("button", { name: "Sign out", exact: true }).click();
  await expect(trail(page)).toBeVisible();
  await page.goto("/");
  await expect(heading(page, "Sign in")).toBeVisible();
});

test("an app asking for a fresh sign-in gets kipitid's sign-in, signed in or not", async ({ page, account }) => {
  await page.goto(`${RP}/login?prompt=login`);
  await expect(heading(page, "Sign in")).toBeVisible();
  await signIn(page, account.email, PASSWORD);
  await expect(page.getByText(`Signed in as ${account.name} (${account.email})`)).toBeVisible();
});

test("a name changed on kipitid reaches the app, which kipitid pokes to pull it", async ({ page, account }) => {
  await page.goto(RP);
  await page.getByRole("link", { name: "Sign in with kipitid" }).click();
  await expect(page.getByText(`Signed in as ${account.name} (${account.email})`)).toBeVisible();

  await page.goto("/");
  const name = page.getByRole("textbox", { name: "Name", exact: true });
  const saved = page.waitForResponse((r) => r.url().endsWith("/api/me") && r.request().method() === "PATCH" && r.ok());
  await name.fill(`${account.name} R`);
  await name.press("Enter");
  await saved;
  account.name = `${account.name} R`;

  // The app takes the poke and pulls in the background: reload until it shows.
  await expect(async () => {
    await page.goto(RP);
    await expect(page.getByText(`Signed in as ${account.name} (${account.email})`)).toBeVisible({ timeout: 1000 });
  }).toPass();
});
