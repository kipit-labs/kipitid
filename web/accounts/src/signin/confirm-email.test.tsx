import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { me, mockApi, renderAccounts, state } from "../test/render.js";
import { ConfirmEmail } from "./confirm-email.js";

beforeEach(() => window.history.replaceState(null, "", "/confirm-email#token=t1"));
afterEach(() => {
  window.history.replaceState(null, "", "/");
  sessionStorage.clear();
});

describe("ConfirmEmail", () => {
  it("changes the email on a click, not when the page opens", async () => {
    const calls = mockApi({ "POST /api/me/email/confirm": { json: { ...me, email: "new@example.com" } } });
    const { navigate } = renderAccounts(<ConfirmEmail />);
    expect(screen.getByText("It replaces me@example.com on your account.")).toBeInTheDocument();
    expect(window.location.hash).toBe("");
    expect(calls).toEqual([]);
    await userEvent.click(screen.getByRole("button", { name: "Use this email" }));
    expect(await screen.findByText("Email changed.")).toBeInTheDocument();
    expect(calls).toEqual([{ method: "POST", url: "/api/me/email/confirm", body: { token: "t1" } }]);
    expect(navigate).toHaveBeenCalledWith("/", { replace: true });
    expect(sessionStorage).toHaveLength(0);
  });

  it("signs in first, and still has the link after", async () => {
    let signedIn = false;
    const calls = mockApi({
      "POST /api/auth/login": () => ((signedIn = true), { json: me }),
      "GET /api/auth/state": () => ({ json: state(signedIn ? { user: me } : {}) }),
      "POST /api/me/email/confirm": { status: 400, json: { error: "no", code: "invalid_email_change" } },
    });
    renderAccounts(<ConfirmEmail />, { auth: state() });
    await userEvent.type(screen.getByLabelText("Email"), "me@example.com");
    await userEvent.type(screen.getByLabelText("Password", { selector: "input" }), "secret-password");
    await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
    await userEvent.click(await screen.findByRole("button", { name: "Use this email" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("This link is invalid, used, expired or for another account");
    expect(calls.at(-1)?.body).toEqual({ token: "t1" });
  });

  it("asks for the second step", () => {
    mockApi({});
    renderAccounts(<ConfirmEmail />, { auth: state({ mfa: ["totp"] }) });
    expect(screen.getByRole("heading", { name: "Two-step sign-in" })).toBeInTheDocument();
  });

  it("is off for an account the home provider signs in", () => {
    renderAccounts(<ConfirmEmail />, { auth: state({ user: me, atProvider: true }) });
    expect(screen.queryByRole("button", { name: "Use this email" })).not.toBeInTheDocument();
  });
});
