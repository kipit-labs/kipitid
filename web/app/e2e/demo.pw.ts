import { expect, test } from "@playwright/test";

let errors: string[];
test.beforeEach(({ page }) => {
  errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
});
test.afterEach(() => expect(errors, "uncaught errors in the page").toEqual([]));

test("opens on the people as their admin, in the language asked for", async ({ page }) => {
  await page.goto("?lang=fr");
  await expect(page.getByRole("heading", { name: "Personnes" })).toBeVisible({ timeout: 30_000 });
  await expect(page.getByText("Démo avec des gens inventés.")).toBeVisible();
  await expect(page.getByText("12 personnes")).toBeVisible();
});

test("shows how far it is while it downloads, and says when it can't start", async ({ page, browserName }) => {
  test.skip(browserName === "webkit", "Playwright can't hold a worker's request in WebKit");
  await page.route("**/server-*.bin", (route) => route.abort());
  await page.goto("?lang=en");
  await expect(page.getByText("The demo couldn't start")).toBeVisible();
  await expect(page.getByRole("progressbar")).toBeHidden();
  await page.unroute("**/server-*.bin");
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route("**/server-*.bin", async (route) => {
    await held;
    await route.continue();
  });
  await page.goto("?lang=en");
  await expect(page.getByText("Getting the demo ready…")).toBeVisible();
  await expect(page.getByRole("progressbar")).toBeVisible();
  release();
  await expect(page.getByRole("heading", { name: "People" })).toBeVisible({ timeout: 30_000 });
});

test("says so when the browser never gives it its service worker", async ({ page }) => {
  await page.addInitScript(() => (navigator.serviceWorker.register = () => new Promise(() => {})));
  await page.goto("?lang=en");
  await expect(page.getByText("The demo couldn't start: this browser is stuck")).toBeVisible({ timeout: 25_000 });
});

test("signs out, and back in with what the page fills in", async ({ page }) => {
  await page.goto("?lang=en");
  await page.getByRole("button", { name: /Account menu/ }).click({ timeout: 30_000 });
  await page.getByRole("menuitem", { name: "Sign out" }).click();
  await expect(page.getByText("sign back in as nora@example.com")).toBeVisible();
  await expect(page.getByRole("button", { name: "Continue with The library" })).toBeVisible();
  await expect(page.getByRole("button", { name: /passkey/i })).toHaveCount(0);
  await page.getByRole("button", { name: "Continue with The library" }).click();
  await expect(page.getByText("this provider is made up")).toBeVisible();
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(page.getByRole("heading", { name: "People" })).toBeVisible();
});

test("an app signs in with it: what it asks, a refusal, then who it is", async ({ page }) => {
  await page.goto("?lang=en");
  await page.getByRole("link", { name: "Open an app that signs in with it" }).click({ timeout: 30_000 });
  const signIn = page.getByRole("button", { name: "Sign in with Linden House" });
  await signIn.click();
  await expect(page.getByRole("heading", { name: "Sign in to Recipes?" })).toBeVisible();
  await page.getByRole("button", { name: "Don't allow" }).click();
  await expect(page.getByText("You didn't let Recipes know who you are")).toBeVisible();
  await signIn.click();
  await page.getByRole("button", { name: "Allow", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Hello Nora" })).toBeVisible();
  await expect(page.getByText("nora@example.com")).toBeVisible();
  // Allowed once, it isn't asked again.
  await page.getByRole("button", { name: "Sign out of Recipes" }).click();
  await signIn.click();
  await expect(page.getByRole("heading", { name: "Hello Nora" })).toBeVisible();
});

test("the log tells of weeks, and what can't be done says so", async ({ page }) => {
  test.slow(); // the demo starts four times, 7 seconds each in WebKit on CI
  await page.goto("?lang=en");
  await expect(page.getByRole("heading", { name: "People" })).toBeVisible({ timeout: 30_000 });
  await page.goto("admin/audit");
  await expect(page.getByRole("button", { name: "Locked out" }).first()).toBeVisible({ timeout: 30_000 });
  await expect(page.getByRole("button", { name: "App sign-in refused" }).first()).toBeVisible();
  await page.goto("admin");
  await page.getByRole("button", { name: "Invite someone" }).click({ timeout: 30_000 });
  await page.getByRole("textbox", { name: "Email" }).fill("ada@example.com");
  await page.getByRole("button", { name: "Invite", exact: true }).click();
  await expect(page.getByText("In the demo it opens nothing")).toBeVisible();
  await page.goto("./");
  await page.getByRole("button", { name: /Account menu/ }).click({ timeout: 30_000 });
  await page.getByRole("menuitem", { name: "Account" }).click();
  await expect(page.getByText("Not in the demo: a passkey would stay on your device")).toBeVisible();
  await expect(page.getByRole("button", { name: "Add a passkey" })).toBeDisabled();
});
