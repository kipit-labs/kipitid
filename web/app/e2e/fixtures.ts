import { test as base, expect, request, type APIRequestContext, type Browser, type BrowserContext, type Page } from "@playwright/test";

export { expect };

export const PASSWORD = "correct horse battery";
export const ADMIN = "admin@e2e.test";

// Every uncaught error in a page fails the test that caused it. Except one: WebKit reports each request still in
// flight when a test navigates away (page.goto) as "… due to access control checks", same-origin ones included.
// shortcut: matched by message; revisit if a Playwright or WebKit update changes the wording.
const cancelledByNavigation = /due to access control checks\.$/;

/** A client IP of its own, sent as X-Real-IP (see playwright.config.ts). */
const clientIP = () => `10.${rand()}.${rand()}.${rand()}`;
const rand = () => Math.floor(Math.random() * 254) + 1;

/** A signed-in API session for the admin. */
export async function adminAPI(baseURL: string | undefined): Promise<APIRequestContext> {
  const api = await request.newContext({ baseURL, extraHTTPHeaders: { "X-Real-IP": clientIP() } });
  const res = await api.post("/api/auth/login", { data: { email: ADMIN, password: PASSWORD } });
  expect(res.ok(), "admin sign-in").toBeTruthy();
  return api;
}

/** An invite link, the way the admin shares it. */
export async function inviteLink(baseURL: string | undefined, email: string): Promise<string> {
  const api = await adminAPI(baseURL);
  const res = await api.post("/api/admin/invites", { data: { email } });
  expect(res.ok(), "invite").toBeTruthy();
  const { link } = await res.json();
  await api.dispose();
  return path(link);
}

/** A link's path and fragment (where its token rides), to open on the test server. */
export const path = (link: string) => new URL(link).pathname + new URL(link).hash;

/** A test's account; a test that changes the password updates it, for the clean-up. */
export type Account = { email: string; name: string; password: string };

type Fixtures = {
  /** A fresh account, joined through an invite link in the UI and signed in on page. */
  account: Account;
  /** A second fresh account, signed in on its own page in its own browser context. */
  member: { page: Page; account: Account };
  /** A signed-out page in its own browser context, as on another device. */
  guest: Page;
  /** The page, signed in as the admin. */
  admin: Page;
};

export const test = base.extend<Fixtures & { errors: string[] }>({
  errors: async ({}, use) => {
    const errors: string[] = [];
    await use(errors);
    expect(errors, "uncaught errors in the page").toEqual([]);
  },
  extraHTTPHeaders: async ({}, use) => use({ "X-Real-IP": clientIP() }),
  context: async ({ context }, use) => {
    await offline(context);
    await use(context);
  },
  page: async ({ page, errors }, use) => {
    watch(page, errors);
    await use(page);
  },
  account: async ({ page, baseURL }, use) => {
    const account = await join(page, baseURL, "Ana");
    await use(account);
    await remove(page, account);
  },
  member: async ({ browser, baseURL, errors, isMobile }, use) => {
    const page = await newPage(browser, baseURL, errors, isMobile);
    const account = await join(page, baseURL, "Bo");
    await use({ page, account });
    await remove(page, account);
    await page.context().close();
  },
  guest: async ({ browser, baseURL, errors, isMobile }, use) => {
    const page = await newPage(browser, baseURL, errors, isMobile);
    await use(page);
    await page.context().close();
  },
  admin: async ({ page }, use) => {
    await page.goto("/");
    await signIn(page, ADMIN, PASSWORD);
    await use(page);
  },
});

/** A page in a browser context of its own, the size of the project's, from a client IP of its own. */
async function newPage(browser: Browser, baseURL: string | undefined, errors: string[], isMobile: boolean): Promise<Page> {
  const context = await browser.newContext({
    baseURL,
    isMobile,
    viewport: isMobile ? { width: 390, height: 844 } : undefined,
    extraHTTPHeaders: { "X-Real-IP": clientIP() },
  });
  await offline(context);
  const page = await context.newPage();
  watch(page, errors);
  return page;
}

// Tests stay offline: kipitid calls no outside service, and nothing may start to.
async function offline(context: BrowserContext) {
  await context.route(
    (url) => url.hostname !== "localhost",
    (route) => route.fulfill({ status: 404, body: "" }),
  );
}

function watch(page: Page, errors: string[]) {
  page.on("pageerror", (e) => {
    if (!cancelledByNavigation.test(e.message)) errors.push(e.message);
  });
}

/** Joins with a fresh account through an invite link, signed in on page. The name is unique to the test. */
async function join(page: Page, baseURL: string | undefined, first: string): Promise<Account> {
  const id = crypto.randomUUID();
  const account = { email: `e2e-${id}@e2e.test`, name: `${first} ${id.slice(0, 8)}`, password: PASSWORD };
  await page.goto(await inviteLink(baseURL, account.email));
  await page.getByLabel("Name").fill(account.name);
  await page.getByLabel("Password").fill(PASSWORD);
  await page.getByRole("button", { name: "Create account" }).click();
  await expect(heading(page, "Account")).toBeVisible();
  return account;
}

/** Deletes the account a test made, signing in again if the test signed it out; gone already is fine. */
async function remove(page: Page, account: Account) {
  await page.request.post("/api/auth/login", { data: { email: account.email, password: account.password } });
  const res = await page.request.delete("/api/me", { data: { password: account.password } });
  expect([204, 401], `delete ${account.email}`).toContain(res.status());
}

/** Signs in on the sign-in page. */
export async function signIn(page: Page, email: string, password: string) {
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Sign in" }).click();
}

export const heading = (page: Page, name: string) => page.getByRole("heading", { level: 1, name, exact: true });

/** A link of the header's or the admin's navigation. */
export const navLink = (page: Page, name: string) => page.getByRole("navigation").getByRole("link", { name, exact: true });
