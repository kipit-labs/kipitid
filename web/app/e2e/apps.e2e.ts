import { type Page } from "@playwright/test";

import { expect, heading, navTo, test, toast } from "./fixtures";
import { PROVISION_SECRET, RP, registerClient } from "./rp";

/** The secret the dialog shows once, which it then closes. */
async function shownSecret(admin: Page, id: string): Promise<string> {
  const dialog = admin.getByRole("dialog", { name: "Set the app up" });
  await expect(dialog.getByRole("group", { name: "Client ID" })).toContainText(id);
  const secret = await dialog.getByRole("group", { name: "Client secret" }).locator("code").textContent();
  await dialog.getByRole("button", { name: "Done" }).click();
  await expect(dialog).toHaveCount(0);
  return secret!;
}

test("an admin adds an app that signs people in, changes it, gives it a new secret and removes it", async ({ admin, member }) => {
  const id = `e2e-album-${crypto.randomUUID().slice(0, 8)}`;
  const name = `Album ${id.slice(-8)}`;
  const signedIn = member.page.getByText(`Signed in as ${member.account.name} (${member.account.email})`);
  const signIn = async () => {
    await member.page.goto(`${RP}/login?as=${id}`);
    await expect(signedIn).toBeVisible();
  };

  await navTo(admin, "Manage apps");
  await expect(heading(admin, "Manage apps")).toBeVisible();
  const apps = admin.getByRole("list", { name: "Manage apps" });
  // Set in KIPITID_CLIENTS: shown, changed only there.
  await expect(apps.getByRole("listitem", { name: "Gallery" })).toContainText("KIPITID_CLIENTS");
  await expect(admin.getByRole("button", { name: "Change Gallery" })).toHaveCount(0);

  await admin.getByRole("button", { name: "Add an app" }).click();
  const form = admin.getByRole("dialog", { name: "Add an app" });
  await form.getByLabel("Client ID").fill(id);
  await form.getByLabel("Name people see").fill(name);
  // Filling the last field opens the next one.
  await form.getByLabel("Redirect URI 1", { exact: true }).fill(`${RP}/callback`);
  await form.getByLabel("Redirect URI 2", { exact: true }).fill("https://twin.example/callback");
  await expect(form.getByLabel("Redirect URI 3", { exact: true })).toHaveValue("");
  await form.getByRole("button", { name: "More settings" }).click();
  await form.getByLabel("Sign-out redirect URI 1", { exact: true }).fill(`${RP}/`);
  await form.getByRole("button", { name: "Add the app" }).click();
  await registerClient(id, { id, secret: await shownSecret(admin, id) });
  await expect(apps.getByRole("listitem", { name })).toContainText("twin.example");

  // Any app: asked before the first sign-in.
  await member.page.goto(`${RP}/login?as=${id}`);
  await expect(heading(member.page, `Sign in to ${name}?`)).toBeVisible();
  await member.page.getByRole("button", { name: "Allow", exact: true }).click();
  await expect(signedIn).toBeVisible();

  const renamed = `${name} bis`;
  await admin.getByRole("button", { name: `Change ${name}` }).click();
  const edit = admin.getByRole("dialog", { name: `Change ${name}` });
  await expect(edit.getByLabel("Redirect URI 1", { exact: true })).toHaveValue(`${RP}/callback`);
  // It has a sign-out URI: its settings show from the start.
  await expect(edit.getByLabel("Sign-out redirect URI 1", { exact: true })).toHaveValue(`${RP}/`);
  await edit.getByRole("button", { name: "Remove https://twin.example/callback" }).click();
  await expect(edit.getByLabel("Redirect URI 2", { exact: true })).toHaveValue("");
  await edit.getByLabel("Name people see").fill(renamed);
  await edit.getByRole("button", { name: "Save" }).click();
  await toast(admin, "App saved.");
  const row = apps.getByRole("listitem", { name: renamed });
  await expect(row).toContainText(id);
  await expect(row).not.toContainText("twin.example");

  // A new secret: the old one works until it is retired, so the app can switch.
  await admin.getByRole("button", { name: `New secret for ${renamed}` }).click();
  await admin.getByRole("alertdialog").getByRole("button", { name: "New secret" }).click();
  const fresh = await shownSecret(admin, id);
  await expect(row).toContainText("Two secrets");
  await signIn();
  await registerClient(id, { id, secret: fresh });
  await admin.getByRole("button", { name: `Retire the old secret of ${renamed}` }).click();
  await admin.getByRole("alertdialog").getByRole("button", { name: "Retire the old secret" }).click();
  await toast(admin, `Old secret of ${renamed} retired.`);
  await expect(row).not.toContainText("Two secrets");
  await signIn();

  await admin.getByRole("button", { name: `Remove ${renamed}` }).click();
  await admin.getByRole("alertdialog").getByRole("button", { name: "Remove" }).click();
  await toast(admin, `${renamed} removed.`);
  await expect(row).toHaveCount(0);
});

test("an app's id and redirect URIs are checked", async ({ admin }) => {
  await admin.goto("/admin/apps");
  await admin.getByRole("button", { name: "Add an app" }).click();
  const form = admin.getByRole("dialog", { name: "Add an app" });
  await form.getByLabel("Client ID").fill("e2e-gallery");
  await form.getByLabel("Name people see").fill("Twin");
  await form.getByLabel("Redirect URI 1", { exact: true }).fill(`${RP}/callback`);
  await form.getByRole("button", { name: "Add the app" }).click();
  await expect(form.getByRole("alert")).toHaveText("An app already has this id.");
  await form.getByLabel("Client ID").fill(`e2e-twin-${crypto.randomUUID().slice(0, 8)}`);
  await form.getByLabel("Redirect URI 1", { exact: true }).fill("http://photos.example/callback");
  await form.getByRole("button", { name: "Add the app" }).click();
  await expect(form.getByRole("alert")).toHaveText("A redirect URI is a full https address (http only on localhost, or a public app's own scheme such as com.example.app:/callback), without # or a user.");
});

test("an admin has a kipit app take this server's theme", async ({ admin, baseURL, request }) => {
  // Of its own, not the shared e2e-rp: the two browsers run this side by side.
  const id = `e2e-chat-${crypto.randomUUID().slice(0, 8)}`;
  const made = await request.post(`${baseURL}/api/provision/clients`, {
    headers: { Authorization: `Bearer ${PROVISION_SECRET}` },
    data: { profile: "kipit", clientId: id, appUrl: RP },
  });
  expect(made.status()).toBe(201);
  await admin.goto("/admin/apps");
  const theme = admin.getByRole("switch", { name: `Use this server's theme in ${id}` });
  await expect(theme).not.toBeChecked();
  await theme.click();
  await toast(admin, `${id} takes this server's theme within 5 minutes, if its version can.`);
  await admin.reload();
  await expect(theme).toBeChecked();
  await theme.click();
  await toast(admin, `${id} goes back to its own look within 5 minutes.`);
  await expect(theme).not.toBeChecked();
  // Only kipit apps can take it.
  await expect(admin.getByRole("switch", { name: "Use this server's theme in Gallery" })).toHaveCount(0);
  await admin.getByRole("button", { name: `Remove ${id}` }).click();
  await admin.getByRole("alertdialog").getByRole("button", { name: "Remove" }).click();
  await toast(admin, `${id} removed.`);
});

test("a public app has no secret, and signs people in with PKCE alone", async ({ admin, member }) => {
  const id = `e2e-notes-${crypto.randomUUID().slice(0, 8)}`;
  const name = `Notes ${id.slice(-8)}`;
  await admin.goto("/admin/apps");
  await admin.getByRole("button", { name: "Add an app" }).click();
  const form = admin.getByRole("dialog", { name: "Add an app" });
  await form.getByLabel("Client ID").fill(id);
  await form.getByLabel("Name people see").fill(name);
  await form.getByLabel("Redirect URI 1", { exact: true }).fill(`${RP}/callback`);
  await form.getByRole("button", { name: "More settings" }).click();
  await form.getByRole("checkbox", { name: "Public" }).check();
  await form.getByRole("checkbox", { name: "No consent screen" }).check();
  await form.getByRole("button", { name: "Add the app" }).click();
  const dialog = admin.getByRole("dialog", { name: "Set the app up" });
  await expect(dialog.getByText("A public app has no secret: it signs in with its client ID and PKCE.")).toBeVisible();
  await expect(dialog.getByRole("group", { name: "Client ID" })).toContainText(id);
  await expect(dialog.getByRole("group", { name: "Client secret" })).toHaveCount(0);
  await dialog.getByRole("button", { name: "Done" }).click();
  const row = admin.getByRole("list", { name: "Manage apps" }).getByRole("listitem", { name });
  await expect(row).toContainText("Public");
  await expect(admin.getByRole("button", { name: `New secret for ${name}` })).toHaveCount(0);

  await registerClient(id, { id, secret: "" });
  await member.page.goto(`${RP}/login?as=${id}`);
  await expect(member.page.getByText(`Signed in as ${member.account.name} (${member.account.email})`)).toBeVisible();

  await admin.getByRole("button", { name: `Remove ${name}` }).click();
  await admin.getByRole("alertdialog").getByRole("button", { name: "Remove" }).click();
  await expect(row).toHaveCount(0);
});

test("an app provisioned over the API signs people in, shows in the panel, and is deleted the same way", async ({ admin, member, baseURL, request }) => {
  const id = `e2e-linked-${crypto.randomUUID().slice(0, 8)}`;
  const name = `Linked ${id.slice(-8)}`;
  const auth = { Authorization: `Bearer ${PROVISION_SECRET}` };
  const res = await request.post(`${baseURL}/api/provision/clients`, {
    headers: auth,
    data: { profile: "oidc", clientId: id, name, redirectURIs: [`${RP}/callback`] },
  });
  expect(res.status()).toBe(201);
  const made = (await res.json()) as { clientId: string; clientSecret: string };
  expect(made.clientId).toBe(id);
  await registerClient(id, { id, secret: made.clientSecret });
  await member.page.goto(`${RP}/login?as=${id}`);
  await member.page.getByRole("button", { name: "Allow", exact: true }).click();
  await expect(member.page.getByText(`Signed in as ${member.account.name} (${member.account.email})`)).toBeVisible();

  await admin.goto("/admin/apps");
  const row = admin.getByRole("list", { name: "Manage apps" }).getByRole("listitem", { name });
  await expect(row).toContainText("Provisioned");

  expect((await request.delete(`${baseURL}/api/provision/clients/${id}`, { headers: auth })).status()).toBe(204);
  await admin.reload();
  await expect(heading(admin, "Manage apps")).toBeVisible();
  await expect(row).toHaveCount(0);
});

test("an admin lets a kipit app use another one", async ({ admin, baseURL, request }) => {
  const [caller, other] = ["plan", "money"].map((n) => `e2e-${n}-${crypto.randomUUID().slice(0, 8)}`);
  for (const clientId of [caller, other]) {
    const made = await request.post(`${baseURL}/api/provision/clients`, {
      headers: { Authorization: `Bearer ${PROVISION_SECRET}` },
      data: { profile: "kipit", clientId, appUrl: RP },
    });
    expect(made.status()).toBe(201);
  }
  await admin.goto("/admin/apps");
  const row = admin.getByRole("listitem", { name: caller, exact: true });
  await row.getByRole("button", { name: `What ${caller} may use` }).click();
  const dialog = admin.getByRole("dialog");
  const choice = dialog.getByRole("group", { name: `What ${caller} may do in ${other}` });
  await expect(choice.getByRole("radio", { name: "Nothing" })).toBeChecked();
  await expect(dialog.getByRole("group", { name: `What ${caller} may do in ${caller}` })).toHaveCount(0);
  await choice.getByRole("radio", { name: "See", exact: true }).click();
  await toast(admin, `${caller}: saved for ${other}.`);
  await expect(choice.getByRole("radio", { name: "See", exact: true })).toBeChecked();
  await choice.getByRole("radio", { name: "Everything", exact: true }).click();
  await expect(choice.getByRole("radio", { name: "Everything", exact: true })).toBeChecked();
  await admin.keyboard.press("Escape");
  await expect(row).toContainText(`Uses ${other}`);
  await admin.reload();
  await expect(row).toContainText(`Uses ${other}`);
  // An app removed takes its place in the others with it.
  for (const id of [other, caller]) {
    await admin.getByRole("button", { name: `Remove ${id}` }).click();
    await admin.getByRole("alertdialog").getByRole("button", { name: "Remove" }).click();
    await toast(admin, `${id} removed.`);
    if (id === other) await expect(row).not.toContainText("Uses");
  }
});
