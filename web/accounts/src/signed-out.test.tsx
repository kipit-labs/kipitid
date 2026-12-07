import { screen } from "@testing-library/react";
import type { ReactNode } from "react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import type { AuthState } from "./api.js";
import { Members } from "./admin/members.js";
import { SecondStep } from "./signin/second-step.js";
import { accountsKeys, useAuthState } from "./state.js";
import { mockApi, renderAccounts, state } from "./test/render.js";

/** The app's screen switch, reading the sign-in state as an app's router does. */
function App({ children }: { children: ReactNode }) {
  return useAuthState().data?.mfa ? children : <p>Sign-in page</p>;
}

const gone = { status: 401, json: { error: "sign in first", code: "signed_out" } };

// The package refetches the sign-in state itself on a 401: the test's QueryClient has no error handler of an app's.
describe("a session gone", () => {
  it("refetches the sign-in state when a query finds the session gone, so the app shows its sign-in", async () => {
    const calls = mockApi({ "GET /api/admin/users": gone, "GET /api/auth/state": { json: state() } });
    const { qc } = renderAccounts(<Members />);
    await expect.poll(() => calls.some((c) => c.url === "/api/auth/state")).toBe(true);
    await expect.poll(() => qc.getQueryData<AuthState>(accountsKeys.state)?.user).toBeUndefined();
  });

  it("goes back to the sign-in when the second step expired", async () => {
    mockApi({ "POST /api/auth/mfa": gone, "GET /api/auth/state": { json: state() } });
    const { qc } = renderAccounts(
      <App>
        <SecondStep methods={["totp"]} />
      </App>,
      { auth: state({ mfa: ["totp"] }) },
    );
    await userEvent.type(screen.getByLabelText("Code"), "123456");
    await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
    expect(await screen.findByText("Sign-in page")).toBeInTheDocument();
    expect(qc.getQueryData<AuthState>(accountsKeys.state)?.mfa).toBeUndefined();
  });
});

describe("the second step's code", () => {
  it("is named a one-time code, for the password managers that don't go by autocomplete", () => {
    renderAccounts(<SecondStep methods={["totp"]} />, { auth: state({ mfa: ["totp"] }) });
    const code = screen.getByLabelText("Code");
    expect(code).toHaveAttribute("autocomplete", "one-time-code");
    expect(code).toHaveAttribute("name", "otp");
    expect(code).toHaveAttribute("id", "otp");
  });
});
