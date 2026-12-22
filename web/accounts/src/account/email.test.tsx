import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { me, mockApi, renderAccounts, state } from "../test/render.js";
import { EmailSection } from "./email.js";

const identities = { "GET /api/me/identities": { json: { password: true, identities: [] } } };

async function ask(name = "Change email") {
  await userEvent.click(screen.getByRole("button", { name }));
  const dialog = within(screen.getByRole("dialog"));
  await userEvent.type(dialog.getByRole("textbox"), "new@example.com");
  await userEvent.type(dialog.getByLabelText(/Password|Mot de passe/), "secret-password");
  await userEvent.click(dialog.getByRole("button", { name }));
}

describe("EmailSection", () => {
  it("says where the link went, with a server sending email", async () => {
    const calls = mockApi({ ...identities, "PUT /api/me/email": { status: 202, json: { verify: true } } });
    renderAccounts(<EmailSection />);
    await ask();
    expect(await screen.findByText(/A link is on its way to new@example.com/)).toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(calls).toContainEqual({ method: "PUT", url: "/api/me/email", body: { email: "new@example.com", password: "secret-password" } });
  });

  it("changes it at once without one", async () => {
    mockApi({ ...identities, "PUT /api/me/email": { json: { ...me, email: "new@example.com" } } });
    const { qc } = renderAccounts(<EmailSection />, { auth: state({ user: me, emailEnabled: false }) });
    await ask();
    expect(await screen.findByText("Email changed.")).toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(qc.getQueryData<{ user: { email: string } }>(["auth"])?.user.email).toBe("new@example.com");
  });

  it("keeps the dialog open on a refusal, in French too", async () => {
    mockApi({ ...identities, "PUT /api/me/email": { status: 409, json: { error: "taken", code: "email_taken" } } });
    renderAccounts(<EmailSection />, { lng: "fr" });
    await ask("Changer d'e-mail");
    expect(await screen.findByText("Un compte utilise déjà cet e-mail.")).toBeInTheDocument();
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });
});
