import { expect, heading, test, toast } from "./fixtures";
import { RP } from "./rp";

// A username is picked once, lower case; changing it warns first, naming the apps the person uses. Usernames are
// never freed, so each run takes new ones.
test("picks a username, then changes it after a warning naming the apps", async ({ page, account }) => {
  const name = `u${crypto.randomUUID().slice(0, 8)}`;
  const field = page.getByRole("textbox", { name: "Username" });
  await expect(field).toHaveValue("");
  await field.fill("Admin");
  await page.getByRole("button", { name: "Save username" }).click();
  await expect(page.getByRole("alert")).toHaveText("This username is reserved: pick another.");
  await field.fill(name.toUpperCase());
  await page.getByRole("button", { name: "Save username" }).click();
  await toast(page, "Username saved.");
  await expect(field).toHaveValue(name);
  await page.reload();
  await expect(field).toHaveValue(name);

  await page.goto(`${RP}/login?as=gallery`);
  await page.getByRole("button", { name: "Allow", exact: true }).click();
  await expect(page.getByText(`Signed in as ${account.name}`)).toBeVisible();
  await page.goto("/");
  await expect(heading(page, "Account")).toBeVisible();
  await field.fill(`${name}.b`);
  await page.getByRole("button", { name: "Change username" }).click();
  const dialog = page.getByRole("alertdialog", { name: `Change your username to ${name}.b?` });
  await expect(dialog).toContainText("Your apps: Gallery.");
  await dialog.getByRole("button", { name: "Change username" }).click();
  await toast(page, "Username saved.");
  await expect(field).toHaveValue(`${name}.b`);
});
