import type { Page } from "@playwright/test";

import { expect, heading, navTo, PASSWORD, test } from "./fixtures";

// A name and an email with nowhere to break are cut or wrapped: they never push a page or a dialog past the screen.
const name = "Maximilianealexandrinawolfeschlegelsteinhausenbergerdorffwelchevoralternwaren";
const email = `${name.toLowerCase().slice(0, 60)}@${name.toLowerCase().slice(0, 60)}.example`;

/** What reaches past the screen's right edge, or past a box it can scroll in. Texts cut with an ellipsis don't. */
const wide = (page: Page) =>
  page.evaluate(() =>
    [...document.querySelectorAll<HTMLElement>("body *")]
      .filter((e) => {
        const box = e.getBoundingClientRect();
        // What it holds may reach further than its own box.
        const right = getComputedStyle(e).overflowX === "visible" ? Math.max(box.right, box.left + e.scrollWidth) : box.right;
        if (!box.width || !e.checkVisibility() || e.closest(".sr-only, svg, [aria-hidden=true]")) return false;
        const scrolls = /auto|scroll/.test(getComputedStyle(e).overflowX) && e.scrollWidth > e.clientWidth;
        const cut = [...ancestors(e)].some((a) => /hidden|clip/.test(getComputedStyle(a).overflowX) && a.getBoundingClientRect().right <= innerWidth);
        return scrolls || (right > innerWidth + 1 && !cut);
        function* ancestors(of: Element) {
          for (let a = of.parentElement; a && a !== document.body; a = a.parentElement) yield a;
        }
      })
      .map((e) => `${e.tagName} ${e.className} ${e.textContent?.slice(0, 40)}`),
  );
const fits = (page: Page) => expect.poll(() => wide(page)).toEqual([]);

test("a long name and email fit the account page, one's own or kept by kipitid", async ({ page, account: _ }) => {
  let atProvider = false;
  await page.route("**/api/auth/state", async (route) => {
    const state = await (await route.fetch()).json();
    await route.fulfill({ json: { ...state, atProvider, atKipitid: atProvider, user: { ...state.user, name, email } } });
  });
  for (atProvider of [false, true]) {
    await page.reload();
    await expect(heading(page, "Account")).toBeVisible();
    await expect(page.getByRole("main").getByText(email)).toBeVisible();
    await fits(page);
  }
  atProvider = false;
  await page.route("**/api/me/email", (route) => route.fulfill({ json: { verify: true } }));
  await page.reload();
  await page.getByRole("button", { name: "Change email" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("New email").fill(email);
  await dialog.getByLabel("Password").fill(PASSWORD);
  await dialog.getByRole("button", { name: "Change email" }).click();
  await expect(page.getByText("A link is on its way to")).toBeVisible();
  await fits(page);

  // A page of a link, which names the address it replaces.
  await page.goto("/confirm-email#token=x");
  await expect(page.getByText(`It replaces ${email}`)).toBeVisible();
  await fits(page);
});

test("a long name and email fit the admin's people and invites, and their dialogs", async ({ admin, member }) => {
  await admin.route("**/api/admin/users", async (route) => {
    const users = (await (await route.fetch()).json()) as { email: string }[];
    await route.fulfill({ json: users.map((u) => (u.email === member.account.email ? { ...u, name, email } : u)) });
  });
  await admin.route("**/api/admin/invites", (route) => route.fulfill({ json: route.request().method() === "POST" ? { id: "y", email, link: "https://id.example.com/invite#token=t", emailSent: true } : [{ id: "x", email, invitedBy: name, createdAt: "2026-12-01T00:00:00Z", expiresAt: "2099-01-01T00:00:00Z" }] }));
  await navTo(admin, "People");
  await expect(admin.getByRole("button", { name, exact: true })).toBeVisible();
  await fits(admin);
  for (const action of ["Password link", "Recovery link", "Make admin", "Signed-in devices", "Ban", "Delete account"]) {
    await admin.getByRole("button", { name: `Actions for ${name}` }).click();
    await admin.getByRole("menuitem", { name: action }).click();
    await expect(admin.getByRole("dialog")).toContainText(name);
    await fits(admin);
    await admin.keyboard.press("Escape");
    await expect(admin.getByRole("dialog")).toHaveCount(0);
  }
  await admin.getByRole("button", { name, exact: true }).click();
  await expect(admin.getByRole("dialog", { name })).toBeVisible();
  await fits(admin);
  await admin.keyboard.press("Escape");
  await expect(admin.getByRole("list", { name: "Pending invites" })).toContainText(email);
  await fits(admin);
  await admin.getByRole("button", { name: "Invite someone" }).click();
  await admin.getByRole("dialog").getByLabel("Email").fill("bo@example.com");
  await admin.getByRole("button", { name: "Invite", exact: true }).click();
  await expect(admin.getByText(`Invite for ${email}`)).toBeVisible();
  await fits(admin);
  await admin.keyboard.press("Escape");
  await admin.getByRole("button", { name: `Revoke the invite of ${email}` }).click();
  await expect(admin.getByRole("alertdialog")).toBeVisible();
  await fits(admin);
});

test("a long email fits the page that says where a link went", async ({ guest }) => {
  await guest.route("**/api/auth/password/forgot", (route) => route.fulfill({ status: 204, body: "" }));
  await guest.route("**/api/auth/state", async (route) => route.fulfill({ json: { ...(await (await route.fetch()).json()), emailEnabled: true } }));
  await guest.goto("/forgot-password");
  await guest.getByLabel("Email").fill(email);
  await guest.getByRole("button").last().click();
  await expect(guest.getByText(email)).toBeVisible();
  await fits(guest);
});
