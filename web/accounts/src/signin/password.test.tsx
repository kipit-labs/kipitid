import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { me, mockApi, renderAccounts, state } from "../test/render.js";
import { ResetPassword } from "./password.js";

beforeEach(() => window.history.replaceState(null, "", "/reset-password#token=t1"));
afterEach(() => {
  window.history.replaceState(null, "", "/");
  sessionStorage.clear();
  vi.unstubAllGlobals();
});

describe("ResetPassword", () => {
  it("asks for an email when the account has none", async () => {
    const calls = mockApi({
      "POST /api/auth/password/reset": (body) =>
        (body as { email?: string }).email ? { json: me } : { status: 400, json: { error: "no email", code: "email_required" } },
      "GET /api/auth/state": { json: state({ user: me }) },
    });
    const { navigate } = renderAccounts(<ResetPassword />, { auth: state() });
    expect(screen.queryByLabelText("Email")).not.toBeInTheDocument();
    await userEvent.type(screen.getByLabelText("New password", { selector: "input" }), "correct horse");
    await userEvent.click(screen.getByRole("button", { name: "Save and sign in" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Give the email you will sign in with.");
    await userEvent.type(screen.getByLabelText("Email"), "eve@example.com");
    await userEvent.click(screen.getByRole("button", { name: "Save and sign in" }));
    await expect.poll(() => navigate.mock.calls).toContainEqual(["/", { replace: true }]);
    expect(calls.filter((c) => c.method === "POST").map((c) => c.body)).toEqual([
      { token: "t1", password: "correct horse" },
      { token: "t1", password: "correct horse", email: "eve@example.com" },
    ]);
  });

  it("asks for it at once when the link says so, and offers a first passkey", async () => {
    vi.stubGlobal("PublicKeyCredential", class {});
    vi.stubGlobal("isSecureContext", true);
    window.history.replaceState(null, "", "/reset-password#token=t1&email=1");
    renderAccounts(<ResetPassword />, { auth: state({ passkeys: true }) });
    expect(screen.getByLabelText("Email")).toBeRequired();
    expect(screen.getByRole("button", { name: "Add a passkey instead" })).toBeInTheDocument();
  });

  it("asks for it with the passkey too, in French", async () => {
    vi.stubGlobal("PublicKeyCredential", class {});
    vi.stubGlobal("isSecureContext", true);
    mockApi({ "POST /api/auth/recover/options": { json: { ceremony: "c", options: {}, code: false, email: true } } });
    renderAccounts(<ResetPassword />, { auth: state({ passkeys: true, passwordsOff: true }), lng: "fr" });
    await userEvent.click(screen.getByRole("button"));
    expect(await screen.findByLabelText("E-mail")).toBeRequired();
  });
});
