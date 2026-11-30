import { auditEntries, expect, heading, inviteLink, navLink, test } from "./fixtures";
import { addProvider } from "./idp";

// Every page opens, with data in it: a component that throws while rendering blanks its page, and fails only a test
// that opens it (fixtures.ts fails it on the uncaught error).
test("opens every signed-out page", async ({ guest }) => {
  for (const [url, title] of [
    ["/", "Sign in"],
    ["/register", "Create your account"],
    ["/forgot-password", "Forgot your password?"],
    ["/reset-password#token=x", "Choose a new password"],
    ["/invite#token=x", "You're invited"],
    ["/verify-email#token=x", "Confirm your email"],
  ]) {
    await guest.goto(url);
    await expect(heading(guest, title)).toBeVisible();
  }
});

test("opens every admin page", async ({ admin, baseURL, isMobile }) => {
  const email = `e2e-${crypto.randomUUID()}@e2e.test`;
  await inviteLink(baseURL, email);
  await admin.goto("/admin");
  await expect(heading(admin, "Admin")).toBeVisible();
  await expect(admin.getByRole("list", { name: "People" })).toContainText("admin@e2e.test");
  await navLink(admin, "Invites").click();
  await expect(admin.getByRole("list", { name: "Pending invites" })).toContainText(email);
  await admin.getByRole("button", { name: `Revoke the invite of ${email}` }).click();
  await admin.getByRole("alertdialog").getByRole("button", { name: "Revoke" }).click();
  await expect(admin.getByText("Invite revoked.")).toBeVisible();
  const idp = await addProvider(baseURL, "link");
  await navLink(admin, "Providers").click();
  await expect(admin.getByRole("list", { name: "Sign-in providers" })).toContainText(idp.name);
  await idp.remove();
  await navLink(admin, "Audit log").click();
  await expect(auditEntries(admin, isMobile).filter({ hasText: email }).filter({ hasText: "Invite revoked" })).toBeVisible();
});

test("a member is sent away from the admin pages", async ({ page, account }) => {
  await page.goto("/admin/audit");
  await expect(heading(page, "Account")).toBeVisible();
  await expect(page.getByText(account.email)).toBeVisible();
});
