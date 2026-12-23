import { ADMIN, auditEntries, expect, heading, navLink, PASSWORD, path, people, signIn, test, type Account } from "./fixtures";
import type { Page } from "@playwright/test";

/** Opens the admin's menu for someone and picks an action. */
async function act(admin: Page, who: Account, action: string) {
  await admin.getByRole("button", { name: `Actions for ${who.name}` }).click();
  await admin.getByRole("menuitem", { name: action }).click();
}

const person = (admin: Page, isMobile: boolean, who: Account) => people(admin, isMobile).filter({ hasText: who.email });

test("invites someone, who joins; a pending invite can be revoked", async ({ admin, guest, isMobile }) => {
  const email = `e2e-${crypto.randomUUID()}@e2e.test`;
  await navLink(admin, "Invites").click();
  // The People page's search is labelled with "email" too: wait for this page, and match the label exactly.
  await expect(heading(admin, "Invites")).toBeVisible();
  await admin.getByLabel("Email", { exact: true }).fill(email);
  await admin.getByRole("button", { name: "Invite", exact: true }).click();
  await expect(admin.getByRole("status")).toHaveText("Copy it now and send it to them: it is shown only once.");
  const link = await admin.locator("code").textContent();
  const pending = admin.getByRole("list", { name: "Pending invites" });
  await expect(pending).toContainText(email);

  await guest.goto(path(link!));
  await expect(heading(guest, "You're invited")).toBeVisible();
  await expect(guest).toHaveURL(/\/invite$/);
  await expect(guest.getByLabel("Email")).toHaveValue(email);
  await guest.getByLabel("Name", { exact: true }).fill("Eve");
  await guest.getByLabel("Username").fill(`eve${email.slice(4, 12)}`);
  await guest.getByLabel("Password").fill(PASSWORD);
  await guest.getByRole("button", { name: "Create account" }).click();
  await expect(heading(guest, "Account")).toBeVisible();

  await admin.reload();
  await expect(admin.getByText(email)).toHaveCount(0);
  await navLink(admin, "People").click();
  await expect(people(admin, isMobile).filter({ hasText: email })).toBeVisible();
  expect((await guest.request.delete("/api/me", { data: { password: PASSWORD } })).status()).toBe(204);

  // A second invite, revoked before it is used.
  await navLink(admin, "Invites").click();
  await expect(heading(admin, "Invites")).toBeVisible();
  const other = `e2e-${crypto.randomUUID()}@e2e.test`;
  await admin.getByLabel("Email", { exact: true }).fill(other);
  await admin.getByRole("button", { name: "Invite", exact: true }).click();
  await expect(pending).toContainText(other);
  await admin.getByRole("button", { name: `Revoke the invite of ${other}` }).click();
  await admin.getByRole("alertdialog").getByRole("button", { name: "Revoke" }).click();
  await expect(admin.getByText("Invite revoked.")).toBeVisible();
  await expect(admin.getByText(other)).toHaveCount(0);
});

test("finds someone, opens their details and their audit log", async ({ admin, member, isMobile }) => {
  const { name, email } = member.account;
  await navLink(admin, "People").click();
  await admin.getByRole("searchbox", { name: "Search by name or email" }).fill(name);
  await expect(people(admin, isMobile)).toHaveCount(1);
  await expect(admin.getByRole("status").filter({ hasText: "1 person" })).toBeVisible();
  await admin.getByRole("radio", { name: "Admins" }).click();
  await expect(admin.getByText("Nobody matches.")).toBeVisible();
  await admin.getByRole("radio", { name: "All" }).click();
  await expect(people(admin, isMobile)).toHaveCount(1);

  await admin.getByRole("button", { name, exact: true }).click();
  const sheet = admin.getByRole("dialog", { name });
  await expect(sheet).toContainText(email);
  await expect(sheet).toContainText("Member");
  await sheet.getByRole("link", { name: "See in the audit log" }).click();
  await expect(heading(admin, "Audit log")).toBeVisible();
  await expect.poll(() => new URL(admin.url()).searchParams.get("email")).toBe(email);
  await expect(auditEntries(admin, isMobile).filter({ hasText: "Joined by invite" })).toBeVisible();
  await expect(auditEntries(admin, isMobile).filter({ hasText: "Invite opened" })).toBeVisible();
});

test("keeps each person's menu in view beside the sidebar, however long the row", async ({ admin, member, isMobile }) => {
  test.skip(isMobile, "desktop widths");
  // Every column at its longest: what an app shows of someone banned at both.
  await admin.route("**/api/admin/users", async (route) => {
    const users = (await (await route.fetch()).json()) as { email: string }[];
    const long = { name: "A very long name that goes on and on", atProvider: true, bannedAtProvider: true, bannedAt: "2026-12-01T00:00:00Z", banReason: "Spam in every one of the comments" };
    await route.fulfill({ json: users.map((u) => (u.email === member.account.email ? { ...u, ...long } : u)) });
  });
  await navLink(admin, "People").click();
  for (const width of [768, 1024, 1280]) {
    await admin.setViewportSize({ width, height: 800 });
    await expect(admin.getByRole("button", { name: "Actions for A very long name" })).toBeInViewport({ ratio: 1 });
    expect(await admin.getByRole("table").or(admin.getByRole("list", { name: "People" })).first().evaluate((e) => e.parentElement!.scrollWidth - e.parentElement!.clientWidth)).toBeLessThanOrEqual(0);
  }
});

test("someone without a name is their email at every width", async ({ admin, member, isMobile }) => {
  await admin.route("**/api/admin/users", async (route) => {
    const users = (await (await route.fetch()).json()) as { email: string }[];
    await route.fulfill({ json: users.map((u) => (u.email === member.account.email ? { ...u, name: "" } : u)) });
  });
  await navLink(admin, "People").click();
  for (const width of isMobile ? [390] : [1024, 1280, 1440]) {
    await admin.setViewportSize({ width, height: 800 });
    const name = admin.getByRole("button", { name: member.account.email, exact: true });
    await expect(name.locator("span").filter({ hasText: member.account.email }).last()).toBeInViewport();
  }
});

test("bans someone with a reason, then lifts it; both are in the audit log", async ({ admin, member, isMobile }) => {
  await navLink(admin, "People").click();
  await act(admin, member.account, "Ban");
  const dialog = admin.getByRole("dialog", { name: `Ban ${member.account.name}?` });
  await dialog.getByLabel("Reason").fill("Spam in the comments");
  await dialog.getByRole("button", { name: "Ban" }).click();
  await expect(admin.getByText(`${member.account.name} is banned.`)).toBeVisible();
  await expect(person(admin, isMobile, member.account)).toContainText("Banned");
  await expect(person(admin, isMobile, member.account)).toContainText("Reason: Spam in the comments");

  // Signed out everywhere, and told why on the next sign-in.
  await member.page.reload();
  await expect(heading(member.page, "Sign in")).toBeVisible();
  await signIn(member.page, member.account.email, PASSWORD);
  await expect(member.page.getByRole("alert")).toHaveText("This account is banned: Spam in the comments");

  await act(admin, member.account, "Lift the ban");
  await admin.getByRole("dialog").getByRole("button", { name: "Lift the ban" }).click();
  await expect(admin.getByText(`${member.account.name} can sign in again.`)).toBeVisible();
  await signIn(member.page, member.account.email, PASSWORD);
  await expect(heading(member.page, "Account")).toBeVisible();

  await navLink(admin, "Audit log").click();
  const entries = auditEntries(admin, isMobile).filter({ hasText: member.account.email });
  await expect(entries.filter({ hasText: "Banned" })).toContainText("admin@e2e.test");
  await expect(entries.filter({ hasText: "Spam in the comments" })).toContainText("Banned");
  await expect(entries.filter({ hasText: "Ban lifted" })).toBeVisible();
});

test("makes someone admin, then not", async ({ admin, member, isMobile }) => {
  await navLink(admin, "People").click();
  await act(admin, member.account, "Make admin");
  await admin.getByRole("dialog").getByRole("button", { name: "Make admin" }).click();
  await expect(admin.getByText(`${member.account.name} is now admin.`)).toBeVisible();
  await expect(person(admin, isMobile, member.account)).toContainText("Admin");
  await member.page.reload();
  await expect(navLink(member.page, "People")).toBeVisible();

  await act(admin, member.account, "Remove admin");
  await admin.getByRole("dialog").getByRole("button", { name: "Remove admin" }).click();
  await expect(admin.getByText(`${member.account.name} is no longer admin.`)).toBeVisible();
  await member.page.reload();
  await expect(heading(member.page, "Account")).toBeVisible();
  await expect(navLink(member.page, "People")).toHaveCount(0);
});

test("hands out a password link, which signs out everywhere", async ({ admin, member, guest }) => {
  await navLink(admin, "People").click();
  await act(admin, member.account, "Password link");
  const dialog = admin.getByRole("dialog", { name: `A password link for ${member.account.name}` });
  await dialog.getByRole("button", { name: "Make the link" }).click();
  await expect(dialog.getByRole("status")).toHaveText("Copy it now and send it to them: it is shown only once.");
  const link = await dialog.locator("code").textContent();

  await guest.goto(path(link!));
  await expect(heading(guest, "Choose a new password")).toBeVisible();
  // The token is taken off the address bar once read.
  await expect(guest).toHaveURL(/\/reset-password$/);
  await guest.getByLabel("New password").fill("a password from the admin");
  await guest.getByRole("button", { name: "Save and sign in" }).click();
  await expect(heading(guest, "Account")).toBeVisible();
  member.account.password = "a password from the admin";

  await member.page.reload();
  await expect(heading(member.page, "Sign in")).toBeVisible();
});

test("signs someone out of a device, then everywhere, without a ban", async ({ admin, member }) => {
  const { name } = member.account;
  await navLink(admin, "People").click();
  await act(admin, member.account, "Signed-in devices");
  const dialog = admin.getByRole("dialog", { name: `Where ${name} is signed in` });
  const devices = dialog.getByRole("list", { name: `Where ${name} is signed in` });
  await expect(devices.getByRole("listitem")).toHaveCount(1);
  await devices.getByRole("button", { name: /^Sign out / }).click();
  await expect(dialog.getByText("Not signed in anywhere.")).toBeVisible();
  await member.page.reload();
  await expect(heading(member.page, "Sign in")).toBeVisible();

  // Not a ban: they sign in again, and the admin signs them out of everything.
  await signIn(member.page, member.account.email, PASSWORD);
  await expect(heading(member.page, "Account")).toBeVisible();
  await admin.reload();
  await act(admin, member.account, "Signed-in devices");
  await expect(devices.getByRole("listitem")).toHaveCount(1);
  await dialog.getByRole("button", { name: "Sign out everywhere" }).click();
  await expect(admin.getByText(`${name} is signed out everywhere.`)).toBeVisible();
  await member.page.reload();
  await expect(heading(member.page, "Sign in")).toBeVisible();
});

test("deletes someone's account once confirmed; it is in the audit log", async ({ admin, member, isMobile }) => {
  const { name, email } = member.account;
  await navLink(admin, "People").click();
  await act(admin, member.account, "Delete account");
  const confirm = admin.getByRole("dialog", { name: `Delete ${name}'s account?` });
  await expect(confirm).toContainText("every connected app deletes what they have there");
  await confirm.getByRole("button", { name: "Delete account" }).click();
  await expect(admin.getByText(`${name}'s account is deleted.`)).toBeVisible();
  await expect(person(admin, isMobile, member.account)).toHaveCount(0);

  await member.page.reload();
  await expect(heading(member.page, "Sign in")).toBeVisible();
  await signIn(member.page, email, PASSWORD);
  await expect(member.page.getByRole("alert")).toBeVisible();

  await navLink(admin, "Audit log").click();
  await expect(auditEntries(admin, isMobile).filter({ hasText: email }).filter({ hasText: "Account deleted" })).toContainText(ADMIN);
});
