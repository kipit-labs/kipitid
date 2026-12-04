import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { accountsKeys } from "../state.js";
import { me, mockApi, renderAccounts, state } from "../test/render.js";
import { LinkAccount } from "./link-account.js";

const home = { name: "kipitid", start: "/auth/kipitid" };
const waiting = { "GET /api/auth/oidc/link": { json: { email: "ana@example.com" } } };
const signedOut = { auth: state(), config: { home, paths: { home: "/me", signIn: "/login" } } };

describe("LinkAccount", () => {
  it("links the account with its password, then goes home", async () => {
    const calls = mockApi({ ...waiting, "POST /api/auth/oidc/link": { json: me } });
    const { navigate } = renderAccounts(<LinkAccount />, signedOut);
    expect(await screen.findByText(/You signed in at kipitid as ana@example.com/)).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText("Password", { selector: "input:not([hidden])" }), "correct horse");
    await userEvent.click(screen.getByRole("button", { name: "Link account" }));
    await expect.poll(() => navigate.mock.calls).toContainEqual(["/me", { replace: true }]);
    expect(calls).toContainEqual({ method: "POST", url: "/api/auth/oidc/link", body: { password: "correct horse" } });
  });

  it("says when the password isn't the account's", async () => {
    mockApi({ ...waiting, "POST /api/auth/oidc/link": { status: 401, json: { error: "wrong", code: "invalid_credentials" } }, "GET /api/auth/state": { json: state() } });
    renderAccounts(<LinkAccount />, signedOut);
    await userEvent.type(await screen.findByLabelText("Password", { selector: "input:not([hidden])" }), "wrong one!");
    await userEvent.click(screen.getByRole("button", { name: "Link account" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("That isn't this account's password.");
  });

  it("links with a passkey when the server takes them, and alone when passwords are off", async () => {
    vi.stubGlobal("PublicKeyCredential", function PublicKeyCredential() {});
    vi.stubGlobal("isSecureContext", true);
    mockApi({ "GET /api/auth/oidc/link": { json: { email: "ana@example.com", passkey: true } } });
    renderAccounts(<LinkAccount />, { ...signedOut, auth: state({ passkeys: true, passwordsOff: true }) });
    expect(await screen.findByRole("button", { name: "Link with a passkey" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Link account" })).not.toBeInTheDocument();
  });

  it("drops the sign-in waiting and goes back to the sign-in", async () => {
    const calls = mockApi({ ...waiting, "DELETE /api/auth/oidc/link": { status: 204 } });
    const { navigate } = renderAccounts(<LinkAccount />, signedOut);
    await userEvent.click(await screen.findByRole("button", { name: "Don't link, cancel" }));
    await expect.poll(() => navigate.mock.calls).toContainEqual(["/login", { replace: true }]);
    expect(calls.map((c) => c.method)).toContain("DELETE");
  });

  it("says the link expired, with a way to sign in again", async () => {
    mockApi({ "GET /api/auth/oidc/link": { status: 400, json: { error: "expired", code: "link_expired" } } });
    renderAccounts(<LinkAccount />, signedOut);
    expect(await screen.findByRole("heading", { name: "Sign in again" })).toBeInTheDocument();
    expect(screen.getByText("This sign-in can no longer be linked: sign in again.")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Sign in" })).toHaveAttribute("href", "/login");
  });

  it("offers the account's passkey when the server says it can link, local login off too", async () => {
    vi.stubGlobal("PublicKeyCredential", function PublicKeyCredential() {});
    vi.stubGlobal("isSecureContext", true);
    mockApi({ "GET /api/auth/oidc/link": { json: { email: "ana@example.com", passkey: true } } });
    renderAccounts(<LinkAccount />, { ...signedOut, auth: state({ localOff: true, passkeys: false }) });
    expect(await screen.findByRole("button", { name: "Link with a passkey" })).toBeInTheDocument();
  });

  it("offers no passkey the account doesn't have, whatever the state says", async () => {
    vi.stubGlobal("PublicKeyCredential", function PublicKeyCredential() {});
    vi.stubGlobal("isSecureContext", true);
    mockApi(waiting);
    renderAccounts(<LinkAccount />, { ...signedOut, auth: state({ passkeys: true }) });
    expect(await screen.findByRole("button", { name: "Link account" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Link with a passkey" })).not.toBeInTheDocument();
  });

  it("takes the linked account's state from the server: it signs in at the provider now", async () => {
    const linked = state({ user: me, atProvider: true });
    mockApi({ ...waiting, "POST /api/auth/oidc/link": { json: me }, "GET /api/auth/state": { json: linked } });
    const { navigate, qc } = renderAccounts(<LinkAccount />, signedOut);
    await userEvent.type(await screen.findByLabelText("Password", { selector: "input:not([hidden])" }), "correct horse");
    await userEvent.click(screen.getByRole("button", { name: "Link account" }));
    await expect.poll(() => navigate.mock.calls).toContainEqual(["/me", { replace: true }]);
    expect(qc.getQueryData(accountsKeys.state)).toEqual(linked);
  });
});
