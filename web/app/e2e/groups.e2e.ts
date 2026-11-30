import { expect, heading, navLink, test, toast } from "./fixtures";
import { RP } from "./rp";

// The RP signs in as Vault, a restricted oidc client: only members of its group e2e-vault:user get in.
test("a restricted app turns away who is in none of its groups, until an admin adds them", async ({ admin, member }) => {
  const { page, account } = member;
  const signInToVault = () => page.goto(`${RP}/login?as=vault`);
  await signInToVault();
  await expect(heading(page, "No access to Vault")).toBeVisible();
  await expect(page.getByRole("alert")).toHaveText("This account may not sign in to this app: ask an admin to add you to one of its groups.");
  await page.getByRole("link", { name: "Back to your account" }).click();
  await expect(heading(page, "Account")).toBeVisible();

  await navLink(admin, "People").click();
  await admin.getByRole("searchbox", { name: "Search by name or email" }).fill(account.name);
  await admin.getByRole("button", { name: account.name, exact: true }).click();
  const sheet = admin.getByRole("dialog", { name: account.name });
  await sheet.getByRole("group", { name: "App groups" }).getByRole("checkbox", { name: "e2e-vault:user" }).check();
  await toast(admin, `${account.name} added to e2e-vault:user.`);

  await signInToVault();
  await expect(page.getByText(`Signed in as ${account.name} (${account.email})`)).toBeVisible();
});
