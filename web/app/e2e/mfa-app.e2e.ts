import { enrollApp, expect, heading, test } from "./fixtures";
import { RP } from "./rp";

// The RP signs in as Locker, an oidc client taking only sign-ins with a second factor.
test("an app taking only second factors has an account without one set one up, then goes on", async ({ page, account }) => {
  await page.goto(`${RP}/login?as=locker`);
  await expect(heading(page, "Locker asks for your second factor")).toBeVisible();
  const go = page.getByRole("button", { name: "Continue to Locker" });
  await expect(go).toBeDisabled();
  await enrollApp(page);
  await go.click();
  await expect(page.getByText(`Signed in as ${account.name} (${account.email})`)).toBeVisible();
});
