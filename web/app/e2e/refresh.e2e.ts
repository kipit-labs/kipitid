import { expect, heading, test, toast } from "./fixtures";
import { RP } from "./rp";

// Gallery, an oidc app, asks to stay connected: the consent screen says so, and its refresh token works until the
// person removes the app from their account page.
test("an app allowed to stay connected refreshes its tokens until the person removes it", async ({ page, account }) => {
  await page.goto(`${RP}/login?as=gallery&offline`);
  await expect(heading(page, "Sign in to Gallery?")).toBeVisible();
  await expect(page.getByRole("list", { name: "What Gallery would know" })).toContainText("Stay connected when you're away");
  await page.getByRole("button", { name: "Allow", exact: true }).click();
  await expect(page.getByText(`Signed in as ${account.name} (${account.email})`)).toBeVisible();
  for (let i = 0; i < 2; i++) {
    await page.goto(`${RP}/refresh`);
    await expect(page.getByText(`Refreshed as ${account.name}`)).toBeVisible();
  }

  await page.goto("/account");
  await page.getByRole("button", { name: "Remove Gallery" }).click();
  await toast(page, "Gallery removed.");
  await page.goto(`${RP}/refresh`);
  await expect(page.getByText("kipitid answered invalid_grant.")).toBeVisible();
});
