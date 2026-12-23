import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { me, mockApi, renderAccounts, state } from "../test/render.js";
import { DeleteAccount } from "./delete-account.js";

const home = { name: "kipitid", start: "/auth/kipitid", account: "https://id.example.com/" };

describe("DeleteAccount", () => {
  it("deletes the account, once the password is typed", async () => {
    const calls = mockApi({ "GET /api/me/identities": { json: { password: true, identities: [] } }, "DELETE /api/me": { status: 204 } });
    renderAccounts(<DeleteAccount />);
    await userEvent.click(screen.getByRole("button", { name: "Delete my account" }));
    const dialog = screen.getByRole("dialog", { name: "Delete your account?" });
    await userEvent.type(within(dialog).getByLabelText("Password"), "secret-password");
    await userEvent.click(within(dialog).getByRole("button", { name: "Delete forever" }));
    await expect.poll(() => calls).toContainEqual({ method: "DELETE", url: "/api/me", body: { password: "secret-password" } });
  });

  it("says leaving the app for an account the home provider signs in: that account stays there", async () => {
    const calls = mockApi({ "DELETE /api/me": { status: 204 } });
    renderAccounts(<DeleteAccount />, { auth: state({ user: me, atProvider: true }), config: { home } });
    expect(screen.getByText("What you have on kipitfit goes for good. Your kipitid account stays.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Delete my account" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Leave kipitfit" }));
    const dialog = screen.getByRole("dialog", { name: "Leave kipitfit?" });
    expect(within(dialog).getByText(/Your kipitid account stays/)).toBeInTheDocument();
    await userEvent.click(within(dialog).getByRole("button", { name: "Leave kipitfit for good" }));
    await expect.poll(() => calls).toContainEqual({ method: "DELETE", url: "/api/me", body: { password: "" } });
  });

  it("says what kipitid keeps too, after the app's own words", async () => {
    mockApi({});
    renderAccounts(<DeleteAccount />, { auth: state({ user: me, atProvider: true, atKipitid: true }), config: { home } });
    const keeps = "Your name, language and friends stay there too, for your other apps.";
    expect(screen.getByText(`What you have on kipitfit goes for good. Your kipitid account stays. ${keeps}`)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Leave kipitfit" }));
    expect(screen.getByRole("dialog", { name: "Leave kipitfit?" })).toHaveTextContent(keeps);
  });

  it("says it in French too", async () => {
    mockApi({});
    renderAccounts(<DeleteAccount />, { lng: "fr", auth: state({ user: me, atProvider: true }), config: { home } });
    expect(screen.getByRole("button", { name: "Quitter kipitfit" })).toBeInTheDocument();
  });
});
