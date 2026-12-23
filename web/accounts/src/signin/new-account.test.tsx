import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { me, mockApi, renderAccounts, state } from "../test/render.js";
import { AcceptInvite, Register, Setup } from "./new-account.js";
import { ForgotPassword } from "./password.js";

const signedOut = (s = {}) => ({ auth: state(s) });

describe("Setup", () => {
  it("goes on to the app's home", async () => {
    const calls = mockApi({ "POST /api/auth/setup": { json: me }, "GET /api/auth/state": { json: state({ user: me }) } });
    const { navigate } = renderAccounts(<Setup />, { ...signedOut({ setupRequired: true }), config: { usernames: false, paths: { home: "/me" } } });
    await userEvent.type(screen.getByLabelText("Setup token"), "t");
    await userEvent.type(screen.getByLabelText("Name"), "Me");
    await userEvent.type(screen.getByLabelText("Email"), "me@example.com");
    await userEvent.type(screen.getByLabelText("Password", { selector: "input" }), "correct horse");
    await userEvent.click(screen.getByRole("button", { name: "Create admin account" }));
    await expect.poll(() => navigate.mock.calls).toContainEqual(["/me", { replace: true }]);
    expect(calls[0].body).toMatchObject({ setupToken: "t" });
  });
});

describe("Register", () => {
  it("makes the account and goes home, without email", async () => {
    const calls = mockApi({ "POST /api/auth/register": { json: me } });
    const { navigate } = renderAccounts(<Register />, { ...signedOut({ emailEnabled: false }), config: { usernames: false, paths: { home: "/me" } } });
    expect(screen.queryByLabelText("Username")).not.toBeInTheDocument();
    await userEvent.type(screen.getByLabelText("Name"), "Me");
    await userEvent.type(screen.getByLabelText("Email"), "me@example.com");
    await userEvent.type(screen.getByLabelText("Password", { selector: "input" }), "correct horse");
    await userEvent.click(screen.getByRole("button", { name: "Create account" }));
    await expect.poll(() => navigate.mock.calls).toContainEqual(["/me", { replace: true }]);
    expect(calls[0].body).toMatchObject({ email: "me@example.com", name: "Me", password: "correct horse" });
  });

  it("mails a link first, in the page's language, when the server sends email", async () => {
    const calls = mockApi({ "POST /api/auth/register": { json: { verify: true } } });
    renderAccounts(<Register />, { ...signedOut(), lng: "fr" });
    await userEvent.type(screen.getByLabelText("Nom"), "Me");
    await userEvent.type(screen.getByLabelText("Nom d'utilisateur"), "me");
    await userEvent.type(screen.getByLabelText("E-mail"), "me@example.com");
    await userEvent.type(screen.getByLabelText("Mot de passe", { selector: "input" }), "correct horse");
    await userEvent.click(screen.getByRole("button", { name: "Créer le compte" }));
    expect(await screen.findByRole("status")).toHaveTextContent("me@example.com");
    expect(calls[0].body).toMatchObject({ email: "me@example.com", language: "fr" });
  });
});

describe("AcceptInvite", () => {
  it("says the page lost its invite without a token", () => {
    renderAccounts(<AcceptInvite />, signedOut());
    expect(screen.getByRole("alert")).toHaveTextContent("This page has lost its invite");
  });

  it("shows whom the invite is for", async () => {
    window.history.replaceState(null, "", "/invite#token=t1");
    mockApi({ "POST /api/invites/preview": { json: { email: "new@example.com" } } });
    renderAccounts(<AcceptInvite />, signedOut());
    expect(await screen.findByLabelText("Email")).toHaveValue("new@example.com");
    expect(window.location.hash).toBe("");
    window.history.replaceState(null, "", "/");
    sessionStorage.clear();
  });
});

describe("ForgotPassword", () => {
  it("sends the link", async () => {
    const calls = mockApi({ "POST /api/auth/password/forgot": { status: 204 } });
    renderAccounts(<ForgotPassword />, signedOut());
    await userEvent.type(screen.getByLabelText("Email"), "me@example.com");
    await userEvent.click(screen.getByRole("button", { name: "Send the link" }));
    expect(await screen.findByRole("status")).toHaveTextContent("If me@example.com has an account");
    expect(calls[0].body).toEqual({ email: "me@example.com" });
  });

  it("says to ask an admin when the server sends no email", () => {
    renderAccounts(<ForgotPassword />, signedOut({ emailEnabled: false }));
    expect(screen.getByText("This server sends no email: ask an admin for a link to choose a new password.")).toBeInTheDocument();
  });
});
