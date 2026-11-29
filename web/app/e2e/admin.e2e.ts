import { auditEntries, expect, heading, navLink, PASSWORD, path, signIn, test, type Account } from "./fixtures";
import type { Page } from "@playwright/test";

/** Opens the admin's menu for someone and picks an action. */
async function act(admin: Page, who: Account, action: string) {
  await admin.getByRole("button", { name: `Actions for ${who.name}` }).click();
  await admin.getByRole("menuitem", { name: action }).click();
}

const person = (admin: Page, who: Account) => admin.getByRole("list", { name: "People" }).getByRole("listitem").filter({ hasText: who.email });

test("invites someone, who joins; a pending invite can be revoked", async ({ admin, guest }) => {
  const email = `e2e-${crypto.randomUUID()}@e2e.test`;
  await navLink(admin, "Admin").click();
  await navLink(admin, "Invites").click();
  await admin.getByLabel("Email").fill(email);
  await admin.getByRole("button", { name: "Invite", exact: true }).click();
  await expect(admin.getByRole("status")).toHaveText("Copy it now and send it to them: it is shown only once.");
  const link = await admin.locator("code").textContent();
  const pending = admin.getByRole("list", { name: "Pending invites" });
  await expect(pending).toContainText(email);

  await guest.goto(path(link!));
  await expect(heading(guest, "You're invited")).toBeVisible();
  await expect(guest).toHaveURL(/\/invite$/);
  await guest.getByLabel("Name").fill("Eve");
  await guest.getByLabel("Password").fill(PASSWORD);
  await guest.getByRole("button", { name: "Create account" }).click();
  await expect(heading(guest, "Account")).toBeVisible();

  await admin.reload();
  await expect(admin.getByText(email)).toHaveCount(0);
  await navLink(admin, "People").click();
  await expect(admin.getByRole("list", { name: "People" })).toContainText(email);
  expect((await guest.request.delete("/api/me", { data: { password: PASSWORD } })).status()).toBe(204);

  // A second invite, revoked before it is used.
  await navLink(admin, "Invites").click();
  const other = `e2e-${crypto.randomUUID()}@e2e.test`;
  await admin.getByLabel("Email").fill(other);
  await admin.getByRole("button", { name: "Invite", exact: true }).click();
  await expect(pending).toContainText(other);
  await admin.getByRole("button", { name: `Revoke the invite of ${other}` }).click();
  await admin.getByRole("alertdialog").getByRole("button", { name: "Revoke" }).click();
  await expect(admin.getByText("Invite revoked.")).toBeVisible();
  await expect(admin.getByText(other)).toHaveCount(0);
});

test("bans someone with a reason, then lifts it; both are in the audit log", async ({ admin, member, isMobile }) => {
  await navLink(admin, "Admin").click();
  await act(admin, member.account, "Ban");
  const dialog = admin.getByRole("dialog", { name: `Ban ${member.account.name}?` });
  await dialog.getByLabel("Reason").fill("Spam in the comments");
  await dialog.getByRole("button", { name: "Ban" }).click();
  await expect(admin.getByText(`${member.account.name} is banned.`)).toBeVisible();
  await expect(person(admin, member.account)).toContainText("Banned");
  await expect(person(admin, member.account)).toContainText("Reason: Spam in the comments");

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

test("makes someone admin, then not", async ({ admin, member }) => {
  await navLink(admin, "Admin").click();
  await act(admin, member.account, "Make admin");
  await admin.getByRole("dialog").getByRole("button", { name: "Make admin" }).click();
  await expect(admin.getByText(`${member.account.name} is now admin.`)).toBeVisible();
  await expect(person(admin, member.account)).toContainText("Admin");
  await member.page.reload();
  await expect(navLink(member.page, "Admin")).toBeVisible();

  await act(admin, member.account, "Remove admin");
  await admin.getByRole("dialog").getByRole("button", { name: "Remove admin" }).click();
  await expect(admin.getByText(`${member.account.name} is no longer admin.`)).toBeVisible();
  await member.page.reload();
  await expect(heading(member.page, "Account")).toBeVisible();
  await expect(navLink(member.page, "Admin")).toHaveCount(0);
});

test("hands out a password link, which signs out everywhere", async ({ admin, member, guest }) => {
  await navLink(admin, "Admin").click();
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
