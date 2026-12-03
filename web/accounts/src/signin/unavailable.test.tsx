import { screen } from "@testing-library/react";
import type { ComponentType } from "react";
import { describe, expect, it } from "vitest";

import type { AuthState } from "../api.js";
import { renderAccounts, state } from "../test/render.js";
import { AcceptInvite, Register, Setup, VerifyEmail } from "./new-account.js";
import { ForgotPassword, ResetPassword } from "./password.js";

const home = { name: "kipitid", start: "/auth/kipitid" };
const localOff = { localOff: true, registrationOpen: false, passkeys: false };

describe("a signed-out page the server turned off", () => {
  it.each<[string, ComponentType, Partial<AuthState>]>([
    ["setup, once done", Setup, { setupRequired: false }],
    ["sign-up, closed", Register, { registrationOpen: false }],
    ["sign-up, home provider only", Register, localOff],
    ["email verification, once sign-up closed", VerifyEmail, { registrationOpen: false }],
    ["email verification, home provider only", VerifyEmail, localOff],
    ["an invite, home provider only", AcceptInvite, localOff],
    ["a forgotten password, home provider only", ForgotPassword, localOff],
    ["a reset link, home provider only", ResetPassword, localOff],
  ])("%s says so instead of a form", (_, Page, off) => {
    renderAccounts(<Page />, { auth: state(off) });
    expect(screen.getByRole("heading", { name: "Not available here" })).toBeInTheDocument();
    expect(screen.getByText("kipitfit doesn't offer this page.")).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });

  it("leads to the home provider when there is one, and not back to a sign-in that is off", () => {
    renderAccounts(<Register />, { auth: state(localOff), config: { home, paths: { home: "/me" } } });
    expect(screen.getByRole("link", { name: "Continue with kipitid" })).toHaveAttribute("href", "/auth/kipitid?next=%2Fme");
    expect(screen.queryByRole("link", { name: "Back to sign in" })).not.toBeInTheDocument();
  });

  it("leads back to the sign-in otherwise", () => {
    renderAccounts(<Register />, { auth: state({ registrationOpen: false }) });
    expect(screen.getByRole("link", { name: "Back to sign in" })).toHaveAttribute("href", "/");
  });

  it("shows the form when it is on", () => {
    renderAccounts(<Setup />, { auth: state({ setupRequired: true }) });
    expect(screen.getByLabelText("Setup token")).toBeInTheDocument();
  });
});
