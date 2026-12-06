import { expect, heading, navLink, PASSWORD, signIn, test, toast } from "./fixtures";
import { registerClient, RP } from "./rp";

// The RP signs in as Vault, a restricted oidc client: only members of its group e2e-vault:user get in.
test("a restricted app turns away who is in none of its groups, until an admin adds them", async ({ admin, member }) => {
  const { page, account } = member;
  await page.goto(`${RP}/login?as=vault`);
  await expect(heading(page, "No access to Vault")).toBeVisible();
  await expect(page.getByRole("alert")).toHaveText(`You're signed in as ${account.email}, which can't use this app. Ask an admin to add you to one of its groups.`);
  const again = page.getByRole("button", { name: "Try again" });
  await again.click();
  await expect(heading(page, "No access to Vault")).toBeVisible();

  await navLink(admin, "People").click();
  await admin.getByRole("searchbox", { name: "Search by name or email" }).fill(account.name);
  await admin.getByRole("button", { name: account.name, exact: true }).click();
  const sheet = admin.getByRole("dialog", { name: account.name });
  await sheet.getByRole("group", { name: "Groups" }).getByRole("checkbox", { name: "e2e-vault:user" }).check();
  await toast(admin, `${account.name} added to e2e-vault:user.`);

  await again.click();
  await expect(page.getByText(`Signed in as ${account.name} (${account.email})`)).toBeVisible();
});

test("turned away from a restricted app, someone signs in with another account", async ({ page, account, member }) => {
  await page.goto(`${RP}/login?as=vault`);
  await expect(page.getByRole("alert")).toContainText(account.email);
  await page.getByRole("link", { name: "Use another account" }).click();
  await expect(heading(page, "Sign in")).toBeVisible();
  await signIn(page, member.account.email, PASSWORD);
  await expect(heading(page, "No access to Vault")).toBeVisible();
  await expect(page.getByRole("alert")).toContainText(member.account.email);
  await page.getByRole("link", { name: "Back to your account" }).click();
  await expect(heading(page, "Account")).toBeVisible();
  // Signed out, for the clean-up to delete this page's account and not the other's.
  await page.request.post("/api/auth/logout");
});

test("a group made by an admin opens a restricted app to who is in it, and closes it once they're out", async ({ admin, member }) => {
  const { page, account } = member;
  const tag = crypto.randomUUID().slice(0, 8);
  const [group, id, name] = [`e2e-family-${tag}`, `e2e-album-${tag}`, `Album ${tag}`];
  await navLink(admin, "Groups").click();
  await admin.getByRole("button", { name: "Add a group" }).click();
  await admin.getByRole("dialog", { name: "Add a group" }).getByLabel("Name").fill(group);
  await admin.getByRole("button", { name: "Add the group" }).click();
  const people = admin.getByRole("dialog", { name: `People in ${group}` });
  const inGroup = people.getByRole("checkbox", { name: account.name });
  await inGroup.click();
  await expect(inGroup).toBeChecked();
  const row = admin.getByRole("list", { name: "Groups" }).getByRole("listitem", { name: group });
  await admin.keyboard.press("Escape");
  await expect(row).toContainText("1 person · No app lets it in");

  await navLink(admin, "Apps").click();
  await admin.getByRole("button", { name: "Add an app" }).click();
  const form = admin.getByRole("dialog", { name: "Add an app" });
  await form.getByLabel("Client ID").fill(id);
  await form.getByLabel("Name people see").fill(name);
  await form.getByLabel("Redirect URI 1", { exact: true }).fill(`${RP}/callback`);
  await form.getByRole("checkbox", { name: "Some groups only" }).check();
  await form.getByRole("checkbox", { name: group }).check();
  await form.getByRole("button", { name: "Add the app" }).click();
  const setUp = admin.getByRole("dialog", { name: "Set the app up" });
  const secret = await setUp.getByRole("group", { name: "Client secret" }).locator("code").textContent();
  await setUp.getByRole("button", { name: "Done" }).click();
  await registerClient(id, { id, secret: secret! });

  await page.goto(`${RP}/login?as=${id}`);
  await page.getByRole("button", { name: "Allow", exact: true }).click();
  await expect(page.getByText(`Signed in as ${account.name} (${account.email})`)).toBeVisible();

  // In use by the app, the group stays; once they are out of it, the app is closed to them.
  await navLink(admin, "Groups").click();
  await expect(row).toContainText(`Let in by ${name}`);
  await admin.getByRole("button", { name: `Delete ${group}` }).click();
  await admin.getByRole("alertdialog").getByRole("button", { name: "Delete" }).click();
  await expect(admin.getByText(`${name} lets this group in: change that first.`)).toBeVisible();
  await admin.getByRole("button", { name: `People in ${group}` }).click();
  await inGroup.click();
  await expect(inGroup).not.toBeChecked();
  await admin.keyboard.press("Escape");
  await expect(row).toContainText("0 people");
  await page.goto(`${RP}/login?as=${id}`);
  await expect(heading(page, `No access to ${name}`)).toBeVisible();

  await navLink(admin, "Apps").click();
  await admin.getByRole("button", { name: `Remove ${name}` }).click();
  await admin.getByRole("alertdialog").getByRole("button", { name: "Remove" }).click();
  await navLink(admin, "Groups").click();
  await admin.getByRole("button", { name: `Delete ${group}` }).click();
  await admin.getByRole("alertdialog").getByRole("button", { name: "Delete" }).click();
  await expect(row).toHaveCount(0);
});
