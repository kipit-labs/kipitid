import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { ConnectionsList } from "./connections-list.js";
import { mockApi, renderSocial } from "./test/render.js";

describe("ConnectionsList", () => {
  it("lists requests, friends and sent requests, each linked to their profile", async () => {
    mockApi({
      "GET /api/social/connections": {
        json: { friends: [{ id: "bo", name: "Bo" }, { id: "cy", name: "" }], incoming: [{ id: "ana", name: "Ana" }], outgoing: [{ id: "di", name: "Di" }] },
      },
    });
    const { navigate } = renderSocial(<ConnectionsList />);
    const requests = await screen.findByRole("list", { name: "Friend requests" });
    expect(within(requests).getByRole("button", { name: "Accept" })).toBeInTheDocument();
    const friends = screen.getByRole("list", { name: "2 friends" });
    expect(within(friends).getAllByRole("listitem")).toHaveLength(2);
    expect(within(friends).getByRole("link", { name: /No name/ })).toHaveAttribute("href", "/u/cy");
    // Unfriending is on their profile.
    expect(within(friends).queryByRole("button")).not.toBeInTheDocument();
    const sent = screen.getByRole("list", { name: "Sent requests" });
    expect(within(sent).getByRole("button", { name: "Cancel request" })).toBeInTheDocument();
    await userEvent.click(within(friends).getByRole("link", { name: /Bo/ }));
    expect(navigate).toHaveBeenCalledWith("/u/bo");
  });

  it("names people with the app's displayName", async () => {
    mockApi({ "GET /api/social/connections": { json: { friends: [{ id: "cy", name: "" }], incoming: [], outgoing: [] } } });
    renderSocial(<ConnectionsList />, { displayName: (p) => p.name || "Unnamed hiker" });
    const friends = await screen.findByRole("list", { name: "1 friend" });
    expect(within(friends).getByRole("link", { name: /Unnamed hiker/ })).toHaveAttribute("href", "/u/cy");
  });

  it.each([
    ["en", "Not on kipitrek yet"],
    ["fr", "Pas encore sur kipitrek"],
  ])("says who hasn't joined the app yet (%s)", async (lng, text) => {
    mockApi({
      "GET /api/social/connections": {
        json: {
          friends: [{ id: "bo", name: "Bo", joined: false }, { id: "cy", name: "Cy", joined: true }, { id: "di", name: "Di" }],
          incoming: [{ id: "ana", name: "Ana", joined: false }],
          outgoing: [],
        },
      },
    });
    renderSocial(<ConnectionsList />, {}, lng);
    const items = await screen.findAllByRole("listitem");
    expect(items.map((li) => within(li).queryByText(text) !== null)).toEqual([true, true, false, false]);
  });

  it("says when there are no friends, and hides empty request lists", async () => {
    mockApi({ "GET /api/social/connections": { json: { friends: [], incoming: [], outgoing: [] } } });
    renderSocial(<ConnectionsList />, {}, "fr");
    expect(await screen.findByText("Pas encore d'amis.")).toBeInTheDocument();
    expect(screen.getByText("Amis")).toBeInTheDocument();
    expect(screen.queryByText(/^0/)).not.toBeInTheDocument();
    expect(screen.queryByRole("list")).not.toBeInTheDocument();
  });

  it("accepting a request refetches the lists", async () => {
    let accepted = false;
    const calls = mockApi({
      "GET /api/social/connections": () => ({
        json: accepted
          ? { friends: [{ id: "ana", name: "Ana" }], incoming: [], outgoing: [] }
          : { friends: [], incoming: [{ id: "ana", name: "Ana" }], outgoing: [] },
      }),
      "PUT /api/social/friends/ana": () => ((accepted = true), { json: { relation: "friends" } }),
    });
    renderSocial(<ConnectionsList />);
    await userEvent.click(await screen.findByRole("button", { name: "Accept" }));
    expect(await screen.findByRole("list", { name: "1 friend" })).toBeInTheDocument();
    expect(screen.queryByRole("list", { name: "Friend requests" })).not.toBeInTheDocument();
    expect(calls.filter((c) => c.url === "/api/social/connections")).toHaveLength(2);
  });

  it("shows a failed load: the app's translation of its own code, else the API's message", async () => {
    mockApi({ "GET /api/social/connections": { status: 401, json: { error: "sign in", code: "unauthorized" } } });
    const { i18n, unmount } = renderSocial(<ConnectionsList />);
    i18n.addResourceBundle("en", "translation", { errors: { unauthorized: "Please sign in again." } });
    expect(await screen.findByRole("alert")).toHaveTextContent("Please sign in again.");
    unmount();
    renderSocial(<ConnectionsList />);
    expect(await screen.findByRole("alert")).toHaveTextContent("sign in");
  });
});
