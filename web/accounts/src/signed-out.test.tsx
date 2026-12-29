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

  it("is sent once its sixth digit is in, pasted with a space or not, and leaves the boxes when refused", async () => {
    const calls = mockApi({ "POST /api/auth/mfa": { status: 401, json: { error: "wrong", code: "wrong_code" } } });
    renderAccounts(<SecondStep methods={["totp"]} />, { auth: state({ mfa: ["totp"] }) });
    const code = screen.getByLabelText("Code");
    await userEvent.type(code, "12a34");
    expect(code).toHaveValue("1234");
    expect(calls).toHaveLength(0);
    await userEvent.clear(code);
    await userEvent.paste("123 456");
    expect(await screen.findByRole("alert")).toHaveTextContent("Wrong code.");
    expect(calls.map((c) => c.body)).toEqual([{ code: "123456" }]);
    expect(code).toHaveValue("");
    expect(screen.queryByRole("button", { name: "Use a recovery code" })).not.toBeInTheDocument();
  });

  it("gives way to a recovery code, sent by the button only", async () => {
    const calls = mockApi({ "POST /api/auth/mfa": { status: 401, json: { error: "wrong", code: "wrong_code" } } });
    renderAccounts(<SecondStep methods={["totp", "recovery"]} />, { auth: state({ mfa: ["totp", "recovery"] }) });
    await userEvent.click(screen.getByRole("button", { name: "Use a recovery code" }));
    await userEvent.type(screen.getByLabelText("Code"), "aaaa-bbbb-cccc-dddd");
    expect(calls).toHaveLength(0);
    await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
    await expect.poll(() => calls.map((c) => c.body)).toEqual([{ code: "aaaa-bbbb-cccc-dddd" }]);
    expect(screen.getByRole("button", { name: "Use the app's code" })).toBeInTheDocument();
  });
});
