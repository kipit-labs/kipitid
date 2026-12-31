import { readFile } from "node:fs/promises";
import { test as base, expect, request, type APIRequestContext, type Browser, type BrowserContext, type Page } from "@playwright/test";

import { totp } from "./totp";

export { expect };

export const PASSWORD = "correct horse battery";
export const ADMIN = "admin@e2e.test";
/** The admin's signed-in session, made by global-setup.ts. */
export const ADMIN_STATE = "e2e-data/admin.json";

// Every uncaught error in a page fails the test that caused it. Except one: WebKit reports each request still in
// flight when a test navigates away (page.goto) as "… due to access control checks", same-origin ones included.
// shortcut: matched by message; revisit if a Playwright or WebKit update changes the wording.
const cancelledByNavigation = /due to access control checks\.$/;

/** A client IP of its own, sent as X-Real-IP (see playwright.config.ts). */
const clientIP = () => `10.${rand()}.${rand()}.${rand()}`;
const rand = () => Math.floor(Math.random() * 254) + 1;

/** A signed-in API session for the admin. */
export async function adminAPI(baseURL: string | undefined): Promise<APIRequestContext> {
  return request.newContext({ baseURL, storageState: ADMIN_STATE, extraHTTPHeaders: { "X-Real-IP": clientIP() } });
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
  // The admin's session from global-setup.ts: signing in again would need a code from a step no other test used.
  admin: async ({ page }, use) => {
    const { cookies } = JSON.parse(await readFile(ADMIN_STATE, "utf8"));
    await page.context().addCookies(cookies);
    await page.goto("/account");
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
  await page.getByLabel("Name", { exact: true }).fill(account.name);
  await page.getByLabel("Username").fill(`u${id.slice(0, 8)}`);
  await page.getByLabel("Password").fill(PASSWORD);
  await page.getByRole("button", { name: "Create account" }).click();
  await toAccount(page);
  return account;
}

/** Deletes the account a test made, signing in again if the test signed it out; gone already is fine. A test that
 * gives the account a second factor ends signed in. */
async function remove(page: Page, account: Account) {
  const del = () => page.request.delete("/api/me", { data: { password: account.password } });
  let res = await del();
  if (res.status() === 401) {
    await page.request.post("/api/auth/login", { data: { email: account.email, password: account.password } });
    res = await del();
  }
  expect([204, 401], `delete ${account.email}`).toContain(res.status());
}

/** Signs in on the sign-in page. */
export async function signIn(page: Page, email: string, password: string) {
  // The field: right after a sign-out, the account page and its Email row may still show.
  await page.getByRole("textbox", { name: "Email" }).fill(email);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
}

/** Waits for a toast to show and stay put. On a phone it slides up over the bottom of the page: a click there while it
 * moves can pass Playwright's hit-target check, made once at the first event, and then land on the toast. Once it is
 * still, a click on what it covers waits for it to go. */
export async function toast(page: Page, text: string) {
  const shown = page.getByRole("region", { name: /^Notifications/ }).getByRole("listitem").filter({ hasText: text });
  await expect(shown).toBeVisible();
  let last = "";
  await expect
    .poll(async () => {
      const box = JSON.stringify(await shown.boundingBox());
      const settled = box === last;
      last = box;
      return settled;
    })
    .toBe(true);
}

export const heading = (page: Page, name: string) => page.getByRole("heading", { level: 1, name, exact: true });

/** Changes the name on the account page, open. */
export async function changeName(page: Page, name: string) {
  await page.getByRole("button", { name: "Change your name" }).click();
  const field = page.getByRole("dialog").getByRole("textbox", { name: "Name" });
  await field.fill(name);
  await field.press("Enter");
}

/** A link of the app's navigation: the sidebar on a desktop, the tab bar on a phone (only the shown one counts). */
export const navLink = (page: Page, name: string) => page.getByRole("navigation", { name: "Main" }).getByRole("link", { name, exact: true });

/** Goes on to the account page from the apps, where a link's sign-in lands. */
export async function toAccount(page: Page) {
  await expect(heading(page, "Your apps")).toBeVisible();
  // A phone has a tab for it; the sidebar has it under the person's name.
  await expect(navLink(page, "Apps")).toBeVisible();
  if (await navLink(page, "Account").isVisible()) await navLink(page, "Account").click();
  else {
    await page.getByRole("button", { name: /Account menu$/ }).click();
    await page.getByRole("menuitem", { name: "Account" }).click();
  }
  await expect(heading(page, "Account")).toBeVisible();
}

/** Shows the link of a page: opens the sidebar's folded groups, or on a phone the More sheet for the pages without a tab. */
export async function showLink(page: Page, name: string) {
  const nav = page.getByRole("navigation", { name: "Main" });
  // The nav first: isVisible doesn't wait, and a page still loading has none yet.
  await expect(navLink(page, "Apps")).toBeVisible();
  if (await navLink(page, name).isVisible()) return;
  const more = nav.getByRole("button", { name: "More" });
  if (await more.isVisible()) {
    await more.click();
    await expect(page.getByRole("dialog", { name: "More" })).toBeVisible();
  } else
    for (const group of ["Access", "Sign-in", "System"]) {
      const fold = nav.getByRole("button", { name: group, exact: true });
      if ((await fold.getAttribute("aria-expanded")) === "false") await fold.click();
    }
  await expect(navLink(page, name)).toBeVisible();
}

/** Opens a page from the navigation. */
export async function navTo(page: Page, name: string) {
  await showLink(page, name);
  await navLink(page, name).click();
  await expect(page.getByRole("dialog", { name: "More" })).toBeHidden();
  // The pointer stays where it clicked, which a finger doesn't: over a toast, it would keep it open for good.
  await page.mouse.move(0, 0);
}

/** The people on the admin's first page, whichever their group. */
export const people = (page: Page) => page.getByRole("list", { name: /^(Admins|Members|Banned)$/ }).getByRole("listitem");

/** The audit log's entries: the rows of its table on a desktop, the items of its day lists on a phone. */
export const auditEntries = (page: Page, isMobile: boolean) =>
  isMobile
    ? page.getByRole("region", { name: "Audit log" }).getByRole("listitem")
    : page.getByRole("table", { name: "Audit log" }).getByRole("row").filter({ has: page.getByRole("cell") });

/** Turns the authenticator app on from the account page, with a code computed from the key shown; returns the key
 * and the recovery codes. */
export async function enrollApp(page: Page): Promise<{ secret: string; codes: string[] }> {
  await page.getByRole("button", { name: "Turn on" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Password").fill(PASSWORD);
  await dialog.getByRole("button", { name: "Continue" }).click();
  await expect(dialog.getByRole("img", { name: "QR code for the authenticator app" })).toBeVisible();
  const secret = (await dialog.locator("code").textContent())!.replace(/\s/g, "");
  await dialog.getByLabel("Code", { exact: true }).fill(totp(secret)); // the sixth digit sends it
  const list = dialog.getByRole("list", { name: "Recovery codes" });
  await expect(list.getByRole("listitem")).toHaveCount(10);
  const codes = await list.getByRole("listitem").allTextContents();
  await dialog.getByRole("button", { name: "I saved them" }).click();
  return { secret, codes };
}
