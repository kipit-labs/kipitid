import { readFile } from "node:fs/promises";

import { expect, heading, navTo, test, toast } from "./fixtures";
import { PASSKEY_ADMIN_STATE, PASSKEY_APP } from "./passkeys";

// Branding is the whole server's, so it is set on the passkey-only one, where no other test looks at it. Runs side
// by side all save the same theme and an "Acme …" name, so each one's checks hold whichever saved last.
test("the admin brands the server: its name, theme and logo show on every page, signed in or not", async ({ page, guest }) => {
  const { cookies } = JSON.parse(await readFile(PASSKEY_ADMIN_STATE, "utf8"));
  await page.context().addCookies(cookies);
  await page.goto(`${PASSKEY_APP}/admin`);
  await navTo(page, "Branding");
  await expect(heading(page, "Branding")).toBeVisible();
  const name = `Acme ${crypto.randomUUID().slice(0, 8)}`;
  const hex = (colour: string) => page.getByRole("group", { name: colour }).getByLabel("Hex");
  const primary = (p = page) => p.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--primary").trim());
  // Save is there only while something is unsaved; discarding goes back to what was.
  await page.getByRole("button", { name: "Forest" }).click();
  await expect(page.getByText("Unsaved changes")).toBeVisible();
  await page.getByRole("button", { name: "Discard" }).click();
  await expect(page.getByRole("button", { name: "Forest" })).toHaveAttribute("aria-pressed", "false");
  await expect(page.getByRole("button", { name: "Save" })).toBeHidden();
  await page.getByLabel("Name", { exact: true }).fill(name);
  // A preset fills the whole theme, and the page shows it before it's saved.
  await page.getByRole("button", { name: "Nord" }).click();
  await expect(page.getByRole("button", { name: "Nord" })).toHaveAttribute("aria-pressed", "true");
  await expect(hex("Tint")).toHaveValue("#4c566a");
  await expect.poll(() => primary()).toBe("#4c6a92");
  await hex("Accent, light theme").fill("#ff4fa3");
  await hex("Accent, dark theme").fill("#6fa8dc");
  await page.getByRole("radio", { name: "Round" }).click();
  await page.getByRole("radio", { name: "Serif" }).click();
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByRole("alert")).toHaveText(
    "This accent is hard to read in its theme: pick a darker one for the light theme, a lighter one for the dark.",
  );
  await hex("Accent, light theme").fill("#0b5394");
  await page.getByRole("button", { name: "Save" }).click();
  await toast(page, "Branding saved");
  await expect(page.getByText(name, { exact: true }).first()).toBeVisible();
  // Never an SVG; a PNG (here a piece of the page) is kept, as a new PNG.
  const upload = page.getByLabel("Upload a logo");
  await upload.setInputFiles({ name: "logo.svg", mimeType: "image/svg+xml", buffer: Buffer.from('<svg xmlns="http://www.w3.org/2000/svg"/>') });
  await expect(page.getByRole("alert")).toHaveText("A logo is a PNG or JPEG image.");
  const png = await page.screenshot({ clip: { x: 0, y: 0, width: 96, height: 64 } });
  await upload.setInputFiles({ name: "logo.png", mimeType: "image/png", buffer: png });
  await expect(page.getByRole("img", { name: "The logo" })).toHaveAttribute("src", /^\/api\/branding\/logo\?v=[0-9a-f]{16}$/);

  await guest.goto(PASSKEY_APP);
  await expect(heading(guest, "Sign in")).toBeVisible();
  await expect(guest.getByText(/^Acme [0-9a-f]{8}$/)).toBeVisible();
  await expect(guest).toHaveTitle(/^Acme [0-9a-f]{8}$/);
  const logoShown = () => guest.evaluate(() => [...document.images].some((i) => i.src.includes("/api/branding/logo?v=") && i.complete && i.naturalWidth > 0));
  await expect.poll(logoShown).toBe(true);
  const css = (v: string) => guest.evaluate((v) => getComputedStyle(document.documentElement).getPropertyValue(v).trim(), v);
  expect(await primary(guest)).toBe("#0b5394");
  expect(await css("--radius")).toBe("1.25rem");
  expect(await css("--app-font")).toContain("ui-serif");
  expect(await css("--background")).toContain("#4c566a");
  await guest.emulateMedia({ colorScheme: "dark" });
  await expect.poll(() => primary(guest)).toBe("#6fa8dc");
});
