import { createHash } from "node:crypto";

import { adminAPI, expect, heading, test } from "./fixtures";
import { RP } from "./rp";

const s256 = (v: string) => createHash("sha256").update(v).digest("base64url");

/** The link a kipit app sends its admin to: its URL, its name and kind, its state and PKCE challenge. */
function connectLink(kind: string, verifier: string) {
  const q = new URLSearchParams({ app_url: RP, name: "Chat", kind, state: "st", code_challenge: s256(verifier) });
  return `/connect?${q}`;
}

// The app is the RP's origin: kipitid's pokes to a connected app stay on this machine.
const connected = new RegExp(`^${RP}/api/kipitid/connected\\?`);

// Connecting adds an app to the panel: each run's kind is its own, so the phone and desktop runs don't take each
// other's client ID.
test("an admin connects a kipit app, which trades its code for a client; a denial sends no code", async ({ admin, baseURL, request }) => {
  const kind = `e2e-chat-${crypto.randomUUID().slice(0, 8)}`;
  const verifier = `e2e-verifier-${crypto.randomUUID()}-0123456789`;

  await admin.goto(connectLink(kind, verifier));
  await expect(heading(admin, "Connect Chat?")).toBeVisible();
  await expect(admin.getByText(`It sends you back to ${new URL(RP).host}.`)).toBeVisible();
  await expect(admin.getByRole("list", { name: "What Chat gets" }).getByRole("listitem")).toHaveCount(2);
  await expect(admin.getByLabel("Client ID")).toHaveValue(kind);
  await admin.getByRole("button", { name: "Don't connect" }).click();
  await admin.waitForURL(connected);
  const denied = new URL(admin.url()).searchParams;
  expect(denied.get("error")).toBe("access_denied");
  expect(denied.get("code")).toBeNull();

  await admin.goto(connectLink(kind, verifier));
  await admin.getByRole("button", { name: "Connect", exact: true }).click();
  await admin.waitForURL(connected);
  const back = new URL(admin.url()).searchParams;
  expect(back.get("state")).toBe("st");
  const res = await request.post(`${baseURL}/api/connect/token`, { data: { code: back.get("code"), codeVerifier: verifier } });
  expect(res.status()).toBe(200);
  const made = await res.json();
  expect(made.clientId).toBe(kind);

  // Listed in the panel as a kipit app, with its poke URL; removed so runs don't pile up.
  await admin.goto("/admin/apps");
  await expect(admin.getByRole("list", { name: "Apps" }).getByRole("listitem", { name: "Chat" }).first()).toBeVisible();
  const api = await adminAPI(baseURL);
  expect((await api.delete(`/api/admin/clients/${kind}`)).status()).toBe(204);
});

test("only an admin can connect an app", async ({ member }) => {
  await member.page.goto(connectLink("e2e-chat", `e2e-verifier-${crypto.randomUUID()}-0123456789`));
  await expect(heading(member.page, "Can't connect this app")).toBeVisible();
  await expect(member.page.getByRole("alert")).toHaveText(/Only an admin of kipitid can connect an app/);
});

test("a broken connect link says what is wrong", async ({ admin }) => {
  await admin.goto(`/connect?app_url=${RP}/evil&kind=chat&state=st&code_challenge=x`);
  await expect(heading(admin, "Can't connect this app")).toBeVisible();
  await expect(admin.getByRole("alert")).toHaveText(/with no path/);
});
