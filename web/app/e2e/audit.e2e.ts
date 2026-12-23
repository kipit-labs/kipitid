import { request, type Page } from "@playwright/test";

import { auditEntries, expect, navLink, test } from "./fixtures";

/** Where the filters other than the search are: the bar on a desktop, a sheet the Filters button opens on a phone (which
 * hides the log while open). */
async function filters(admin: Page, isMobile: boolean) {
  if (!isMobile) return admin.getByRole("group", { name: "Filters" });
  await admin.getByRole("button", { name: /^Filters/ }).click();
  return admin.getByRole("dialog", { name: "Filters" });
}

const param = (page: Page, name: string) => new URL(page.url()).searchParams.get(name);

test("filters the audit log from the bar and from its rows, in a link that keeps them", async ({ admin, baseURL, isMobile }) => {
  // Someone tries an address with no account three times, from an IP of their own.
  const email = `e2e-${crypto.randomUUID()}@e2e.test`;
  const ip = `10.${[1, 2, 3].map(() => Math.floor(Math.random() * 254) + 1).join(".")}`;
  const intruder = await request.newContext({ baseURL, extraHTTPHeaders: { "X-Real-IP": ip } });
  for (let i = 0; i < 3; i++) {
    expect((await intruder.post("/api/auth/login", { data: { email, password: "guess guess" } })).status()).toBe(401);
  }
  await intruder.dispose();

  await navLink(admin, "Audit log").click();
  await admin.getByRole("searchbox", { name: "Search" }).fill(email);
  await expect.poll(() => param(admin, "q")).toBe(email);
  const entries = auditEntries(admin, isMobile);
  await expect(entries).toHaveCount(3);
  await expect(entries.first()).toContainText("Failed sign-in");

  // A value in a row filters on itself.
  await entries.first().getByRole("button", { name: email }).click();
  await expect.poll(() => param(admin, "email")).toBe(email);
  await entries.first().getByRole("button", { name: ip }).click();
  await expect.poll(() => param(admin, "ip")).toBe(ip);
  await admin.getByRole("searchbox", { name: "Search" }).fill("");
  await expect.poll(() => param(admin, "q")).toBeNull();
  await expect(entries).toHaveCount(3);

  // Alarming only keeps them; adding an event they aren't leaves nothing.
  let bar = await filters(admin, isMobile);
  await bar.getByRole("button", { name: "Alarming only" }).click();
  await expect(bar.getByRole("button", { name: "Alarming only" })).toHaveAttribute("aria-pressed", "true");
  await expect.poll(() => param(admin, "kind")).toContain("sign_in_failed");
  if (isMobile) await bar.getByRole("button", { name: "Done" }).click();
  await expect(entries).toHaveCount(3);
  bar = await filters(admin, isMobile);
  await bar.getByRole("button", { name: "9 event types" }).click();
  await admin.getByRole("option", { name: "Failed sign-in" }).click();
  await expect.poll(() => param(admin, "kind")?.includes("sign_in_failed")).toBe(false);
  await admin.keyboard.press("Escape");
  if (isMobile) await bar.getByRole("button", { name: "Done" }).click();
  await expect(admin.getByText("Nothing matches these filters")).toBeVisible();

  // The view is a link.
  await admin.goto(`/admin/audit?email=${encodeURIComponent(email.toUpperCase())}&kind=sign_in_failed`);
  await expect(entries).toHaveCount(3);
  if (isMobile) await expect(admin.getByRole("list", { name: "Filters on" })).toContainText("Failed sign-in");
  else await expect(admin.getByRole("button", { name: `Account: ${email.toUpperCase()}` })).toBeVisible();

  bar = await filters(admin, isMobile);
  await bar.getByRole("button", { name: "Clear filters" }).click();
  await expect.poll(() => new URL(admin.url()).search).toBe("");
});

test("shows a long email and IP address whole, the admin's too", async ({ admin, isMobile }) => {
  const email = "alexandrine.delacroix-montgomery.administration@subsidiary.example-company.com";
  const ip = "2001:0db8:85a3:0000:0000:8a2e:0370:7334";
  const event = { id: "1", at: new Date().toISOString(), kind: "banned", email, actor: email, ip, userAgent: "", detail: "" };
  await admin.route("**/api/admin/audit?*", (route) => route.fulfill({ json: [event] }));
  await navLink(admin, "Audit log").click();
  const entry = auditEntries(admin, isMobile).first();
  await expect(entry.getByRole("button", { name: email })).toHaveCount(2);
  await expect(entry.getByRole("button", { name: ip })).toBeVisible();
  const cut = await entry.locator("*").evaluateAll((els) => els.filter((e) => e.clientWidth && e.scrollWidth > e.clientWidth + 1).map((e) => e.textContent));
  expect(cut).toEqual([]);
});
