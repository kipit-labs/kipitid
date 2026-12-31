import { expect, heading, test, toast } from "./fixtures";
import { RP } from "./rp";

// The RP signs in as Gallery, an oidc client: any app, which asks before its first sign-in.
test("an app asks before its first sign-in; refused, then allowed, then listed on the account page and removed", async ({ page, account }) => {
  const signInToGallery = () => page.goto(`${RP}/login?as=gallery`);
  const screen = () => heading(page, "Sign in to Gallery?");
  await signInToGallery();
  await expect(screen()).toBeVisible();
  await expect(page.getByText(`It sends you back to ${new URL(RP).host}.`)).toBeVisible();
  const scopes = page.getByRole("list", { name: "What Gallery would know" });
  await expect(scopes.getByRole("listitem")).toHaveText(["Who you are on kipitid, to recognise you", "Your name, picture and language", "Your email address"]);
  await page.getByRole("button", { name: "Don't allow" }).click();
  await expect(page.getByText("kipitid answered access_denied.")).toBeVisible();

  await signInToGallery();
  await page.getByRole("button", { name: "Allow", exact: true }).click();
  await expect(page.getByText(`Signed in as ${account.name} (${account.email})`)).toBeVisible();
  await signInToGallery();
  await expect(page.getByText(`Signed in as ${account.name} (${account.email})`)).toBeVisible();

  await page.goto("/account");
  const apps = page.getByRole("list", { name: "Apps you allowed" });
  await expect(apps.getByRole("listitem")).toHaveCount(1);
  await expect(apps).toContainText("Gallery");
  await page.getByRole("button", { name: "Remove Gallery" }).click();
  await toast(page, "Gallery removed.");
  await expect(apps).toHaveCount(0);
  await signInToGallery();
  await expect(screen()).toBeVisible();
});

test("a consent screen of a request gone says so", async ({ page, account: _ }) => {
  await page.goto("/consent?authRequest=nope");
  await expect(heading(page, "Sign-in expired")).toBeVisible();
  await expect(page.getByRole("alert")).toHaveText(/go back to the app and sign in again/);
});
