import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { mockApi, renderAccounts } from "../test/render.js";
import type { KipitidLink } from "../types.gen.js";
import { connectResult } from "../state.js";
import { KipitidConnection } from "./kipitid.js";

const none: KipitidLink = { issuer: "", clientId: "", env: false, pending: false, synced: false };
const link = (l: Partial<KipitidLink>) => ({ "GET /api/admin/kipitid": { json: { ...none, ...l } } });

afterEach(() => window.history.replaceState(null, "", "/"));

describe("connectResult", () => {
  it("reads kipitid's answer and keeps the rest of the query", () => {
    expect(connectResult("?tab=x&kipitid=connected")).toEqual({ connected: true, code: null, search: "?tab=x" });
    expect(connectResult("?kipitid_error=connect_denied")).toEqual({ connected: false, code: "connect_denied", search: "" });
  });
});

describe("KipitidConnection", () => {
  it("sends the admin to kipitid with the address typed and this page", async () => {
    const calls = mockApi({ ...link({}), "POST /api/admin/kipitid": { json: { redirect: "https://id.example.com/connect?state=s" } } });
    const assign = vi.fn();
    vi.stubGlobal("location", { ...window.location, assign, pathname: "/admin/settings", search: "" });
    renderAccounts(<KipitidConnection />);
    await userEvent.type(await screen.findByRole("textbox", { name: "kipitid's address" }), "id.example.com");
    await userEvent.click(screen.getByRole("button", { name: "Connect" }));
    await vi.waitFor(() => expect(assign).toHaveBeenCalledWith("https://id.example.com/connect?state=s"));
    expect(calls.at(-1)?.body).toEqual({ issuer: "id.example.com", page: "/admin/settings" });
    vi.unstubAllGlobals();
  });

  it("says what went wrong, from the form or from kipitid's answer", async () => {
    window.history.replaceState(null, "", "/admin?kipitid_error=connect_denied");
    mockApi({ ...link({}), "POST /api/admin/kipitid": { status: 400, json: { code: "not_kipitid" } } });
    renderAccounts(<KipitidConnection />);
    expect(await screen.findByRole("alert")).toHaveTextContent("kipitid's admin didn't connect the app.");
    expect(window.location.search).toBe("");
    await userEvent.type(await screen.findByRole("textbox", { name: "kipitid's address" }), "example.com");
    await userEvent.click(screen.getByRole("button", { name: "Connect" }));
    expect(await screen.findByText("This address isn't a kipitid that connects apps.")).toBeInTheDocument();
  });

  it("says once that it connected, and takes kipitid's answer off the address bar", async () => {
    window.history.replaceState(null, "", "/admin?tab=x&kipitid=connected");
    mockApi(link({ issuer: "https://id.example.com", clientId: "app", pending: true }));
    renderAccounts(<KipitidConnection />);
    await screen.findByRole("status");
    expect(await screen.findAllByText(/^Connected to kipitid: restart/)).toHaveLength(1);
    expect(window.location.search).toBe("?tab=x");
  });

  it("shows a connection waiting for a restart, and disconnects it", async () => {
    const calls = mockApi({
      ...link({ issuer: "https://id.example.com", clientId: "app", pending: true, at: "2026-12-06T12:00:00Z" }),
      "DELETE /api/admin/kipitid": { status: 204 },
    });
    renderAccounts(<KipitidConnection />);
    expect(await screen.findByRole("status")).toHaveTextContent(/Restart .* to finish/);
    expect(screen.getByText("https://id.example.com")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Disconnect" }));
    await userEvent.click(await screen.findByRole("button", { name: "Disconnect" }));
    await vi.waitFor(() => expect(calls.some((c) => c.method === "DELETE")).toBe(true));
  });

  it.each([
    ["the environment's", { env: true }, /environment/],
    ["a synced one", { synced: true, clientId: "app" }, /people are in/],
  ])("offers no disconnect for %s", async (_, l, text) => {
    mockApi(link({ issuer: "https://id.example.com", ...l }));
    renderAccounts(<KipitidConnection />);
    expect(await screen.findByText(text)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Disconnect" })).not.toBeInTheDocument();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
  });
});
