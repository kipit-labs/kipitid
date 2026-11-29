import { expect, heading, PASSWORD, signIn, test } from "./fixtures";
import { RP } from "./rp";

const trail = (page: import("@playwright/test").Page) => page.getByRole("heading", { name: "Trail", exact: true });

test("an app signs in through kipitid with no consent screen, and signing out of it signs out of kipitid", async ({ page, account }) => {
  await page.goto(RP);
  await page.getByRole("link", { name: "Sign in with kipitid" }).click();
  await expect(page.getByText(`Signed in as ${account.name} (${account.email})`)).toBeVisible();

  await page.getByRole("link", { name: "Sign out" }).click();
  await expect(trail(page)).toBeVisible();
  await expect(page.getByText("Signed out of Trail.")).toBeVisible();
  await page.goto("/");
  await expect(heading(page, "Sign in")).toBeVisible();
});

test("an app sends a signed-out person to kipitid's sign-in, and gets them back", async ({ page, account }) => {
  await page.getByRole("button", { name: "Sign out", exact: true }).click();
  await expect(heading(page, "Sign in")).toBeVisible();

  await page.goto(RP);
  await page.getByRole("link", { name: "Sign in with kipitid" }).click();
  await expect(heading(page, "Sign in")).toBeVisible();
  await signIn(page, account.email, "not the password");
  await expect(page.getByRole("alert")).toHaveText("Wrong email or password.");
  await signIn(page, account.email, PASSWORD);
  await expect(page.getByText(`Signed in as ${account.name} (${account.email})`)).toBeVisible();
});
