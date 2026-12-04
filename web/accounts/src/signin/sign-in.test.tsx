import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { accountsKeys } from "../state.js";
import { me, mockApi, renderAccounts, state } from "../test/render.js";
import { SignIn } from "./sign-in.js";

const signedOut = (s = {}) => ({ auth: state(s) });

describe("SignIn", () => {
  it("signs in with email and password, in the app's name", async () => {
    const calls = mockApi({ "POST /api/auth/login": { json: me } });
    const { qc } = renderAccounts(<SignIn />, signedOut());
    expect(screen.getByText("Welcome back to kipitfit.")).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText("Email"), "me@example.com");
    await userEvent.type(screen.getByLabelText("Password", { selector: "input" }), "correct horse");
    await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
    await expect.poll(() => qc.getQueryData<{ user?: unknown }>(accountsKeys.state)?.user).toEqual(me);
    expect(calls[0]).toEqual({ method: "POST", url: "/api/auth/login", body: { email: "me@example.com", password: "correct horse" } });
  });

  it("moves on to the second step the server asks for", async () => {
    mockApi({ "POST /api/auth/login": { json: { mfa: ["totp"] } } });
    const { qc } = renderAccounts(<SignIn />, signedOut());
    await userEvent.type(screen.getByLabelText("Email"), "me@example.com");
    await userEvent.type(screen.getByLabelText("Password", { selector: "input" }), "correct horse");
    await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
    await expect.poll(() => qc.getQueryData<{ mfa?: string[] }>(accountsKeys.state)?.mfa).toEqual(["totp"]);
  });

  it("says why it failed, in the app's words when it has them", async () => {
    mockApi({ "POST /api/auth/login": { status: 401, json: { error: "invalid credentials", code: "invalid_credentials" } } });
    renderAccounts(<SignIn />, signedOut());
    await userEvent.type(screen.getByLabelText("Email"), "me@example.com");
    await userEvent.type(screen.getByLabelText("Password", { selector: "input" }), "wrong");
    await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Wrong email or password.");
  });

  it("prefers the app's translation of an error", async () => {
    mockApi({ "POST /api/auth/login": { status: 401, json: { error: "invalid credentials", code: "invalid_credentials" } } });
    renderAccounts(<SignIn />, { ...signedOut(), own: { errors: { invalid_credentials: "Nope." } } });
    await userEvent.type(screen.getByLabelText("Email"), "me@example.com");
    await userEvent.type(screen.getByLabelText("Password", { selector: "input" }), "wrong");
    await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Nope.");
  });

  it("links to sign-up and the password reset through the app's router", async () => {
    const { navigate } = renderAccounts(<SignIn />, { ...signedOut(), config: { paths: { register: "/join", forgotPassword: "/forgot" } } });
    expect(screen.getByRole("link", { name: "Forgot your password?" })).toHaveAttribute("href", "/forgot");
    await userEvent.click(screen.getByRole("link", { name: "Create one" }));
    expect(navigate).toHaveBeenCalledWith("/join");
  });

  it("has no form when the home provider is the only way in", () => {
    renderAccounts(<SignIn />, { ...signedOut({ localOff: true, registrationOpen: true }), config: { home: { name: "kipitid", start: "/auth/kipitid" } } });
    expect(screen.queryByLabelText("Email")).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Create one" })).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Continue with kipitid" }).getAttribute("href")).toMatch(/^\/auth\/kipitid\?next=/);
  });

  it("asks for no password when passwords are off", () => {
    renderAccounts(<SignIn />, signedOut({ passwordsOff: true, passkeys: true }));
    expect(screen.queryByLabelText("Password", { selector: "input" })).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Lost your passkey?" })).toBeInTheDocument();
  });

  it("shows the outside providers", async () => {
    mockApi({ "POST /api/auth/external/google/start": { json: { url: "about:blank" } } });
    renderAccounts(<SignIn />, signedOut({ providers: [{ id: "google", name: "Google" }] }));
    expect(screen.getByRole("button", { name: "Continue with Google" })).toBeInTheDocument();
  });

  it("takes the new session's state from the server, not the signed-out one's", async () => {
    const signedIn = state({ user: me, atProvider: true, adminAccess: "provider_mfa_required" });
    mockApi({ "POST /api/auth/login": { json: me }, "GET /api/auth/state": { json: signedIn } });
    const { qc } = renderAccounts(<SignIn />, signedOut());
    await userEvent.type(screen.getByLabelText("Email"), "me@example.com");
    await userEvent.type(screen.getByLabelText("Password", { selector: "input" }), "correct horse");
    await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
    await expect.poll(() => qc.getQueryData(accountsKeys.state)).toEqual(signedIn);
  });
});
