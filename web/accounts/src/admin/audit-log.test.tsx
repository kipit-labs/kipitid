import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { mockApi, renderAccounts } from "../test/render.js";
import type { AuditEvent } from "../types.gen.js";
import { AuditLog } from "./audit-log.js";

const event: AuditEvent = { id: "2", at: "2026-11-29T12:00:00Z", kind: "banned", email: "ana@example.com", actor: "me@example.com", ip: "192.0.2.1", userAgent: "", detail: "spam" };

beforeEach(() => vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() })));

describe("AuditLog", () => {
  it("lists the events, the app's own kinds and one it doesn't know too; a value filters on itself", async () => {
    mockApi({ "GET /api/admin/audit?q=a": { json: [event, { ...event, id: "1", kind: "exported" }, { ...event, id: "0", kind: "from_later" }] } });
    const { navigate } = renderAccounts(<AuditLog search="?q=a" kinds={[{ kind: "exported", category: "app", label: "Data exported" }]} />);
    const table = await screen.findByRole("table", { name: "Audit log" });
    expect(within(table).getByRole("button", { name: "Data exported" })).toBeInTheDocument();
    expect(within(table).getByRole("button", { name: "from_later" })).toBeInTheDocument();
    await userEvent.click(within(table).getByRole("button", { name: "Banned" }));
    expect(navigate).toHaveBeenCalledWith("/?kind=banned&q=a", { replace: true });
    await userEvent.click(within(table).getAllByRole("button", { name: "ana@example.com" })[0]);
    expect(navigate).toHaveBeenLastCalledWith("/?email=ana%40example.com&q=a", { replace: true });
  });

  it("says when nothing matches, and clears the filters", async () => {
    mockApi({ "GET /api/admin/audit?kind=exported": { json: [] } });
    const { navigate } = renderAccounts(<AuditLog search="?kind=exported,nope" kinds={[{ kind: "exported", category: "app", label: "Data exported" }]} />, { lng: "fr" });
    expect(await screen.findByText("Rien ne correspond à ces filtres")).toBeInTheDocument();
    await userEvent.click(screen.getAllByRole("button", { name: "Effacer les filtres" })[0]);
    expect(navigate).toHaveBeenCalledWith("/", { replace: true });
  });

  it("gets the page after the last event", async () => {
    const page = Array.from({ length: 100 }, (_, i) => ({ ...event, id: String(200 - i) }));
    const calls = mockApi({ "GET /api/admin/audit?": { json: page }, "GET /api/admin/audit?before=101": { json: [event] } });
    renderAccounts(<AuditLog search="" />);
    await userEvent.click(await screen.findByRole("button", { name: "Show older" }));
    await vi.waitFor(() => expect(screen.getAllByRole("row")).toHaveLength(102));
    expect(calls).toHaveLength(2);
    expect(screen.queryByRole("button", { name: "Show older" })).not.toBeInTheDocument();
  });
});
