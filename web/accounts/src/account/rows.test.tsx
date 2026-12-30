import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { me, mockApi, renderAccounts, state } from "../test/render.js";
import { AccountPage } from "./account-page.js";
import { PasswordSection } from "./password.js";
import { ProfileSection } from "./profile.js";
import { UsernameSection } from "./username.js";

const identities = { "GET /api/me/identities": { json: { password: true, identities: [] } } };
const named = state({ user: { ...me, username: "me.too" } });
const open = async (name: string) => {
  await userEvent.click(screen.getByRole("button", { name }));
  return within(screen.getByRole("dialog"));
};

describe("a setting's row", () => {
  it("shows the name, changed in a dialog", async () => {
    const calls = mockApi({ "PATCH /api/me": { json: { ...me, name: "Robin" } } });
    renderAccounts(<ProfileSection />);
    const dialog = await open("Change your name");
    await userEvent.clear(dialog.getByRole("textbox", { name: "Name" }));
    await userEvent.type(dialog.getByRole("textbox", { name: "Name" }), "Robin{Enter}");
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(calls).toContainEqual({ method: "PATCH", url: "/api/me", body: { name: "Robin" } });
    expect(screen.getByRole("group", { name: "Name" })).toHaveTextContent("Robin");
  });

  it("keeps the dialog and what was typed when the name isn't saved", async () => {
    mockApi({ "PATCH /api/me": { status: 500, json: { error: "down" } } });
    renderAccounts(<ProfileSection />);
    const dialog = await open("Change your name");
    await userEvent.type(dialog.getByRole("textbox", { name: "Name" }), " Q{Enter}");
    expect(await screen.findByText("Couldn't save")).toBeInTheDocument();
    expect(dialog.getByRole("textbox", { name: "Name" })).toHaveValue("Me Q");
  });

  it("warns before a username change, in the app's words", async () => {
    const calls = mockApi({ "PUT /api/me/username": { json: { ...me, username: "robin" } } });
    renderAccounts(<UsernameSection warning="Gallery knows you by it." />, { auth: named });
    const dialog = await open("Change username");
    expect(dialog.getByText("Gallery knows you by it.")).toBeInTheDocument();
    const submit = dialog.getByRole("button", { name: "Change username" });
    expect(submit).toBeDisabled();
    await userEvent.clear(dialog.getByRole("textbox"));
    await userEvent.type(dialog.getByRole("textbox"), "robin");
    await userEvent.click(submit);
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(calls.map((c) => c.body)).toContainEqual({ username: "robin" });
    expect(screen.getByRole("group", { name: "Username" })).toHaveTextContent("robin");
  });

  it("asks an account without a username to choose one, with no warning", async () => {
    mockApi({});
    renderAccounts(<UsernameSection warning="Gallery knows you by it." />);
    const dialog = await open("Choose a username");
    expect(dialog.queryByText("Gallery knows you by it.")).not.toBeInTheDocument();
    expect(dialog.getByRole("button", { name: "Save username" })).toBeDisabled();
  });

  it("forgets typed passwords when the dialog closes, and says why a change was refused", async () => {
    mockApi({ ...identities, "PUT /api/me/password": { status: 403, json: { error: "no", code: "wrong_password" } } });
    renderAccounts(<PasswordSection />);
    let dialog = await open("Change password");
    await userEvent.type(dialog.getByLabelText("Current password"), "not the password");
    await userEvent.type(dialog.getByLabelText("New password"), "a brand new password");
    await userEvent.click(dialog.getByRole("button", { name: "Change password" }));
    expect(await dialog.findByRole("alert")).toHaveTextContent("Wrong password.");
    await userEvent.keyboard("{Escape}");
    dialog = await open("Change password");
    expect(dialog.getByLabelText("Current password")).toHaveValue("");
  });
});

describe("who is signed in", () => {
  const routes = { ...identities, "GET /api/me/mfa": { json: { totp: false, recoveryCodes: 0, passkeys: [] } }, "GET /api/me/sessions": { json: [] } };

  it("shows the email once on the account page: in its row", () => {
    mockApi(routes);
    renderAccounts(<AccountPage />, { auth: named });
    expect(screen.getByText("@me.too")).toBeInTheDocument();
    expect(screen.getAllByText(/me@example.com/)).toHaveLength(1);
    expect(screen.getByRole("group", { name: "Email" })).toHaveTextContent("me@example.com");
  });

  it("shows it under the name when it can't be changed here", () => {
    mockApi(routes);
    renderAccounts(<AccountPage />, { auth: state({ user: { ...me, username: "me.too" }, atProvider: true }), config: { home: { name: "Acme", start: "/x" } } });
    expect(screen.getByText("@me.too · me@example.com")).toBeInTheDocument();
    expect(screen.queryByRole("group", { name: "Email" })).not.toBeInTheDocument();
  });

  it("opens the profile on a page of the app's own", () => {
    mockApi({});
    renderAccounts(<ProfileSection />);
    expect(screen.getByText("me@example.com")).toBeInTheDocument();
  });
});
