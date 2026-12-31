import { adminAPI, expect, heading, navLink, navTo, PASSWORD, signIn, test, toast } from "./fixtures";
import { RP } from "./rp";

const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64");

test("signing in lands on the apps the person may open, each opening where it lives", async ({ guest, account, isMobile }) => {
  await guest.goto("/");
  await signIn(guest, account.email, PASSWORD);
  await expect(heading(guest, "Your apps")).toBeVisible();
  await expect(navLink(guest, "Apps")).toHaveAttribute("aria-current", "page");
  const apps = guest.getByRole("list", { name: "Your apps" });
  await expect(apps.getByRole("link", { name: /^Gallery/ })).toHaveAttribute("href", `${RP}/`);
  // Restricted to a group they aren't in; and one without a page to open.
  await expect(apps.getByText("Vault")).toHaveCount(0);
  await expect(apps.getByText("Locker")).toHaveCount(0);
  expect(await guest.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "no sideways scroll").toBe(true);
  if (isMobile) await expect(guest.getByRole("navigation").getByRole("link")).toHaveText(["Apps", "Account"]);
  await apps.getByRole("link", { name: /^Gallery/ }).click();
  await expect(guest).toHaveURL(`${RP}/`);
});

test("an admin sets where an app opens, and its logo", async ({ admin, member, baseURL }) => {
  const id = `e2e-films-${crypto.randomUUID().slice(0, 8)}`;
  const api = await adminAPI(baseURL);
  const made = await api.post("/api/admin/clients", { data: { id, name: id, redirectURIs: [`${RP}/callback`] } });
  expect(made.status()).toBe(201);
  try {
    const tile = member.page.getByRole("list", { name: "Your apps" }).getByRole("link", { name: new RegExp(`^${id}`) });
    await member.page.goto("/");
    await expect(heading(member.page, "Your apps")).toBeVisible();
    await expect(member.page.getByRole("link", { name: /^Gallery/ })).toBeVisible();
    await expect(tile).toHaveCount(0);

    await navTo(admin, "Manage apps");
    await admin.getByRole("button", { name: `Change ${id}` }).click();
    const form = admin.getByRole("dialog", { name: `Change ${id}` });
    await form.getByLabel("App's address").fill("ftp://films.example");
    await form.getByRole("button", { name: "Save" }).click();
    await expect(form.getByRole("alert")).toHaveText("An app's address is a full http or https address.");
    await form.getByLabel("App's address").fill("https://films.example/web");
    await form.getByRole("button", { name: "Save" }).click();
    await toast(admin, "App saved.");

    await admin.getByRole("button", { name: `Logo of ${id}` }).click();
    const logo = admin.getByRole("dialog", { name: `Logo of ${id}` });
    await logo.getByLabel("Upload a logo").setInputFiles({ name: "logo.svg", mimeType: "image/svg+xml", buffer: Buffer.from("<svg/>") });
    await expect(logo.getByRole("alert")).toHaveText("A logo is a PNG or JPEG image.");
    await logo.getByLabel("Upload a logo").setInputFiles({ name: "logo.png", mimeType: "image/png", buffer: png });
    await expect(logo.getByRole("button", { name: "Remove the logo" })).toBeVisible();

    await member.page.reload();
    await expect(tile).toHaveAttribute("href", "https://films.example/web");
    await expect.poll(() => tile.locator("img").evaluate((i: HTMLImageElement) => i.naturalWidth)).toBe(1);

    await logo.getByRole("button", { name: "Remove the logo" }).click();
    await expect(logo.getByRole("button", { name: "Remove the logo" })).toHaveCount(0);
    await member.page.reload();
    await expect(tile).toBeVisible();
    await expect(tile.locator("img")).toHaveCount(0);
  } finally {
    await api.delete(`/api/admin/clients/${id}`);
    await api.dispose();
  }
});
