import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { mockApi, renderAccounts } from "../test/render.js";
import { Agents } from "./agents.js";
import { ConnectAgent } from "./connect-agent.js";

const config = { agentScopes: { read: "See your workouts", write: "Change your routines" } };
const agent = { id: "a1", name: "Claude Code", host: "claude.ai", scopes: ["read"], createdAt: "2026-12-01T00:00:00Z", expiresAt: "2027-01-01T00:00:00Z" };

describe("Agents", () => {
  it("lists what each agent may do, and disconnects one", async () => {
    let list = [agent];
    const calls = mockApi({
      "GET /api/me/agents": () => ({ json: list }),
      "DELETE /api/me/agents/a1": () => {
        list = [];
        return { status: 204 };
      },
    });
    renderAccounts(<Agents />, { config });
    for (const fact of ["claude.ai", "Not used yet", "See your workouts"]) expect(await screen.findByText(fact)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Disconnect Claude Code" }));
    expect(await screen.findByText(/^None\. Add http:\/\/localhost.*\/mcp to an AI agent/)).toBeInTheDocument();
    expect(calls.map((c) => c.method)).toEqual(["GET", "DELETE", "GET"]);
  });
});

describe("ConnectAgent", () => {
  const query = {
    response_type: "code",
    client_id: "https://claude.ai/client.json",
    redirect_uri: "http://localhost:7/cb",
    state: "s&t",
    scope: "read write",
    resource: "https://fit.example/mcp",
    code_challenge: "c",
    code_challenge_method: "S256",
  };
  const consent = { name: "Claude Code", host: "claude.ai", redirectHost: "localhost", local: true, scopes: ["read", "write"] };
  const open = () => window.history.replaceState(null, "", `/connect-agent?${new URLSearchParams({ ...query, extra: "x" })}`);
  afterEach(() => {
    window.history.replaceState(null, "", "/");
    vi.unstubAllGlobals();
  });

  it("shows who asks and for what, and grants the scopes kept", async () => {
    open();
    const calls = mockApi({
      "POST /api/me/agents/consent": { json: consent },
      // Refused here: where the browser goes next isn't jsdom's to follow (the apps' e2e tests do).
      "POST /api/me/agents": { status: 400, json: { code: "agent_request", error: "no" } },
    });
    renderAccounts(<ConnectAgent />, { config });
    expect(await screen.findByRole("heading", { name: "Connect Claude Code to kipitfit?" })).toBeInTheDocument();
    expect(screen.getByText("Identified by claude.ai. The answer goes to a program on this computer.")).toBeInTheDocument();
    expect(screen.getByText(/signed in as me@example.com/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("checkbox", { name: "Change your routines" }));
    await userEvent.click(screen.getByRole("button", { name: "Allow" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("This connection request isn't valid.");
    await userEvent.click(screen.getByRole("button", { name: "Don't allow" }));
    await waitFor(() => expect(calls).toHaveLength(3));
    expect(calls.map((c) => c.body)).toEqual([query, { request: query, scopes: ["read"] }, { request: query, scopes: [] }]);
    await userEvent.click(screen.getByRole("checkbox", { name: "See your workouts" }));
    expect(screen.getByRole("button", { name: "Allow" })).toBeDisabled();
  });

  it("names the host the answer goes to when it isn't this computer", async () => {
    open();
    mockApi({ "POST /api/me/agents/consent": { json: { ...consent, local: false, redirectHost: "claude.com" } } });
    renderAccounts(<ConnectAgent />, { config });
    expect(await screen.findByText("Identified by claude.ai. The answer goes to claude.com.")).toBeInTheDocument();
  });

  it("says why an agent can't connect", async () => {
    open();
    mockApi({ "POST /api/me/agents/consent": { status: 400, json: { code: "agent_client", error: "no" } } });
    renderAccounts(<ConnectAgent />, { config });
    expect(await screen.findByRole("heading", { name: "This agent can't connect" })).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent("couldn't be identified");
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });
});
