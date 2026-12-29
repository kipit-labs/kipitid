import { auditEntries, expect, heading, inviteLink, navLink, navTo, people, test } from "./fixtures";
import { addProvider } from "./idp";

// Every page opens, with data in it: a component that throws while rendering blanks its page, and fails only a test
// that opens it (fixtures.ts fails it on the uncaught error).
test("opens every signed-out page", async ({ guest, baseURL }) => {
  const invite = await inviteLink(baseURL, `e2e-${crypto.randomUUID()}@e2e.test`);
  // Each path differs from the one before: a change of fragment alone reloads nothing.
  for (const [url, title] of [
    ["/invite#token=x", "This invite doesn't work"],
    ["/", "Sign in"],
    ["/register", "Create your account"],
    ["/forgot-password", "Forgot your password?"],
    ["/reset-password#token=x", "Choose a new password"],
    ["/verify-email#token=x", "Confirm your email"],
    ["/confirm-email#token=x", "Sign in"],
    [invite, "You're invited"],
    ["/sign-out", "Sign in"],
  ]) {
    await guest.goto(url);
    await expect(heading(guest, title)).toBeVisible();
  }
});

test("opens every admin page", async ({ admin, baseURL, isMobile }) => {
  const email = `e2e-${crypto.randomUUID()}@e2e.test`;
  await inviteLink(baseURL, email);
  await admin.goto("/admin");
  await expect(heading(admin, "People")).toBeVisible();
  // One navigation landmark, whichever the viewport shows: the sidebar or the tab bar.
  await expect(admin.getByRole("navigation", { name: "Main" })).toHaveCount(1);
  await expect(admin.getByRole("navigation")).toHaveCount(1);
  await expect(people(admin, isMobile).filter({ hasText: "admin@e2e.test" })).toBeVisible();
  await navTo(admin, "Invites");
  // A phone has no tab for the invites: they are under More.
  if (isMobile) await expect(admin.getByRole("navigation").getByRole("link")).toHaveText(["Account", "People", "Apps"]);
  else await expect(navLink(admin, "Invites")).toHaveAttribute("aria-current", "page");
  await expect(navLink(admin, "People")).toHaveAttribute("aria-current", "false");
  await expect(admin.getByRole("list", { name: "Pending invites" })).toContainText(email);
  await admin.getByRole("button", { name: `Revoke the invite of ${email}` }).click();
  await admin.getByRole("alertdialog").getByRole("button", { name: "Revoke" }).click();
  await expect(admin.getByText("Invite revoked.")).toBeVisible();
  const idp = await addProvider(baseURL, "link");
  await navTo(admin, "Providers");
  await expect(admin.getByRole("list", { name: "Sign-in providers" })).toContainText(idp.name);
  await idp.remove();
  await navTo(admin, "Apps");
  await expect(admin.getByRole("list", { name: "Apps" })).toContainText("Gallery");
  await navTo(admin, "Groups");
  await expect(heading(admin, "Groups")).toBeVisible();
  await navTo(admin, "Branding");
  await expect(heading(admin, "Branding")).toBeVisible();
  await expect(admin.getByRole("group", { name: "Accent, dark theme" })).toBeVisible();
  await navTo(admin, "Audit log");
  await expect(auditEntries(admin, isMobile).filter({ hasText: email }).filter({ hasText: "Invite revoked" })).toBeVisible();
});

test("a member is sent away from the admin pages", async ({ page, account }) => {
  await page.goto("/admin/audit");
  await expect(heading(page, "Account")).toBeVisible();
  await expect(page.getByRole("main").getByText(account.email)).toBeVisible();
});

// The top of the page, the sidebar's or on phones the bar's, says which release runs; the avatar's menu signs out.
test("shows the version and the account menu", async ({ page, account: _ }) => {
  await page.goto("/");
  await expect(page.getByText(/^v\d+\.\d+\.\d+$/).filter({ visible: true })).toBeVisible();
  await page.getByRole("button", { name: /Account menu$/ }).click();
  await page.getByRole("menuitem", { name: "Sign out" }).click();
  await expect(heading(page, "Sign in")).toBeVisible();
});
