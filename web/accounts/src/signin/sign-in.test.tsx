import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { DeleteAccount } from "../account/delete-account.js";
import { accountsKeys, useSignOut } from "../state.js";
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

describe("SignIn, the home provider the only way in", () => {
  const onlyHome = { ...signedOut({ localOff: true, registrationOpen: true }), config: { home: { name: "kipitid", start: "/auth/kipitid" } } };
  const button = () => screen.queryByRole("link", { name: "Continue with kipitid" });
  const replace = vi.fn();
  const at = (path: string) => {
    vi.unstubAllGlobals();
    window.history.replaceState(null, "", path);
    vi.stubGlobal("location", { ...window.location, replace, assign: vi.fn() });
  };
  beforeEach(() => {
    sessionStorage.clear();
    localStorage.clear();
    replace.mockClear();
    at("/c/general?m=1");
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
    window.history.replaceState(null, "", "/");
  });

  it("goes straight there, and back to the page", () => {
    renderAccounts(<SignIn />, onlyHome);
    expect(replace).toHaveBeenCalledExactlyOnceWith("/auth/kipitid?next=%2Fc%2Fgeneral%3Fm%3D1");
    expect(button()).not.toBeInTheDocument();
  });

  it.each([
    ["other ways in", { ...onlyHome, auth: state({}) }],
    ["another provider too", { ...onlyHome, auth: state({ localOff: true, providers: [{ id: "google", name: "Google" }] }) }],
  ])("stays with %s", (_, opts) => {
    renderAccounts(<SignIn />, opts);
    expect(replace).not.toHaveBeenCalled();
    expect(button()).toBeInTheDocument();
  });

  it("stays to say why the sign-in there failed", () => {
    at("/?external_error=banned");
    renderAccounts(<SignIn />, onlyHome);
    expect(replace).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toBeInTheDocument();
    expect(button()).toBeInTheDocument();
    expect(screen.queryByLabelText("Email")).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Create one" })).not.toBeInTheDocument();
  });

  it("stays when it just came back still signed out, rather than loop", () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    renderAccounts(<SignIn />, onlyHome).unmount();
    const again = renderAccounts(<SignIn />, onlyHome);
    expect(replace).toHaveBeenCalledTimes(1);
    expect(button()).toBeInTheDocument();
    again.unmount();
    vi.setSystemTime(Date.now() + 31_000);
    renderAccounts(<SignIn />, onlyHome);
    expect(replace).toHaveBeenCalledTimes(2);
  });

  it.each([
    ["can't be read", "getItem"],
    ["can't be written", "setItem"],
  ] as const)("stays when the browser's storage %s: nothing would stop a loop", (_, method) => {
    vi.spyOn(Storage.prototype, method).mockImplementation(() => {
      throw new Error("blocked");
    });
    renderAccounts(<SignIn />, onlyHome);
    expect(replace).not.toHaveBeenCalled();
    expect(button()).toBeInTheDocument();
  });

  it("stays after a sign-out, in the other tabs too: the provider may still have its session", async () => {
    let answer = () => {};
    vi.stubGlobal("fetch", () => new Promise((resolve) => (answer = () => resolve(new Response(null, { status: 204 })))));
    function SignOut() {
      const out = useSignOut();
      return <button onClick={() => out.mutate()}>Sign out</button>;
    }
    const app = renderAccounts(<SignOut />, { ...onlyHome, auth: state({ user: me }) });
    await userEvent.click(screen.getByRole("button", { name: "Sign out" }));
    app.unmount();
    sessionStorage.clear(); // another tab, told it is signed out before the answer
    renderAccounts(<SignIn />, onlyHome);
    expect(replace).not.toHaveBeenCalled();
    expect(button()).toBeInTheDocument();
    answer();
  });

  it("stays after leaving the app: the provider still has its session, and would make the account again", async () => {
    const calls = mockApi({ "DELETE /api/me": { status: 204 } });
    const app = renderAccounts(<DeleteAccount />, { ...onlyHome, auth: state({ user: me, atProvider: true, localOff: true }) });
    await userEvent.click(screen.getByRole("button", { name: "Leave kipitfit" }));
    await userEvent.click(screen.getByRole("button", { name: "Leave kipitfit for good" }));
    await expect.poll(() => calls).toContainEqual({ method: "DELETE", url: "/api/me", body: { password: "" } });
    app.unmount();
    renderAccounts(<SignIn />, onlyHome);
    expect(replace).not.toHaveBeenCalled();
    expect(button()).toBeInTheDocument();
  });
});
