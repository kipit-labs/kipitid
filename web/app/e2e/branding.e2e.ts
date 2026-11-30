import { readFile } from "node:fs/promises";

import { expect, heading, navLink, test, toast } from "./fixtures";
import { PASSKEY_ADMIN_STATE, PASSKEY_APP } from "./passkeys";

// Branding is the whole server's, so it is set on the passkey-only one, where no other test looks at it. Runs side
// by side all save the same accents and an "Acme …" name, so each one's checks hold whichever saved last.
test("the admin brands the server: its name and accents show on every page, signed in or not", async ({ page, guest }) => {
  const { cookies } = JSON.parse(await readFile(PASSKEY_ADMIN_STATE, "utf8"));
  await page.context().addCookies(cookies);
  await page.goto(`${PASSKEY_APP}/admin`);
  await navLink(page, "Branding").click();
  await expect(heading(page, "Branding")).toBeVisible();
  const name = `Acme ${crypto.randomUUID().slice(0, 8)}`;
  await page.getByLabel("Name").fill(name);
  await page.getByLabel("Accent, light theme").fill("#ff4fa3");
  await page.getByLabel("Accent, dark theme").fill("#6fa8dc");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByRole("alert")).toHaveText(
    "This accent is hard to read in its theme: pick a darker one for the light theme, a lighter one for the dark.",
  );
  await page.getByLabel("Accent, light theme").fill("#0b5394");
  await page.getByRole("button", { name: "Save" }).click();
  await toast(page, "Branding saved");
  await expect(page.getByText(name, { exact: true }).first()).toBeVisible();

  await guest.goto(PASSKEY_APP);
  await expect(heading(guest, "Sign in")).toBeVisible();
  await expect(guest.getByText(/^Acme [0-9a-f]{8}$/)).toBeVisible();
  await expect(guest).toHaveTitle(/^Acme [0-9a-f]{8}$/);
  const primary = () => guest.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--primary").trim());
  expect(await primary()).toBe("#0b5394");
  await guest.emulateMedia({ colorScheme: "dark" });
  await expect.poll(primary).toBe("#6fa8dc");
});
