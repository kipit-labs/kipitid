import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { AppVisibility } from "./app-visibility.js";
import { BlockButton } from "./block-button.js";
import { ConnectionsList } from "./connections-list.js";
import { ProfileHeader } from "./profile-header.js";
import { mockApi, renderSocial } from "./test/render.js";

const ana = { id: "ana", name: "Ana" };

describe("BlockButton", () => {
  it("blocks only once confirmed, saying what stays public", async () => {
    const calls = mockApi({ "PUT /api/social/blocks/ana": { status: 204 } });
    const { onChange } = renderSocial(<BlockButton person={ana} relation="friends" />);
    await userEvent.click(screen.getByRole("button", { name: "Block" }));
    const dialog = screen.getByRole("alertdialog", { name: "Block Ana?" });
    expect(dialog).toHaveTextContent("What you share with everyone stays public: they can still see it when signed out.");
    expect(calls).toEqual([]);
    await userEvent.click(within(dialog).getByRole("button", { name: "Block" }));
    expect(await screen.findByText("Ana is blocked")).toBeInTheDocument();
    expect(calls).toEqual([{ method: "PUT", url: "/api/social/blocks/ana", body: undefined }]);
    expect(onChange).toHaveBeenCalledWith({ type: "block", personId: "ana" });
  });

  it("says a block failed", async () => {
    mockApi({ "PUT /api/social/blocks/ana": { status: 502, json: { error: "kipitid is down" } } });
    renderSocial(<BlockButton person={ana} relation="none" />);
    await userEvent.click(screen.getByRole("button", { name: "Block" }));
    await userEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Block" }));
    expect(await screen.findByText("kipitid is down")).toBeInTheDocument();
  });

  it("offers nothing for oneself or signed out", () => {
    renderSocial(<BlockButton person={ana} relation="self" />);
    renderSocial(<BlockButton person={ana} relation="none" />, { viewerId: undefined });
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });
});

describe("someone blocked", () => {
  it("has a profile saying so, with Unblock alone", async () => {
    const calls = mockApi({ "DELETE /api/social/blocks/ana": { status: 204 } });
    renderSocial(<ProfileHeader profile={{ user: ana, visibility: "private", relation: "blocked", canView: false }} />);
    expect(screen.getByText("You blocked Ana.")).toBeInTheDocument();
    expect(screen.getAllByRole("button")).toHaveLength(1);
    await userEvent.click(screen.getByRole("button", { name: "Unblock" }));
    expect(await screen.findByText("Ana is unblocked")).toBeInTheDocument();
    expect(calls).toHaveLength(1);
  });

  it("is listed under the friends", async () => {
    mockApi({
      "GET /api/social/connections": { json: { friends: [], incoming: [], outgoing: [] } },
      "GET /api/social/blocks": { json: [ana] },
    });
    renderSocial(<ConnectionsList />);
    const list = await screen.findByRole("list", { name: "Blocked people" });
    expect(list).toHaveTextContent("Ana");
    expect(within(list).getByRole("button", { name: "Unblock" })).toBeInTheDocument();
  });
});

describe("AppVisibility", () => {
  it("leaves kipitid's from what is in force, and goes back to it", async () => {
    const onChange = vi.fn();
    const { unmount } = renderSocial(<AppVisibility value="friends" kipitid="friends" own={false} onChange={onChange} />);
    expect(screen.queryByRole("radiogroup")).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("switch", { name: "Same as kipitid (Friends)" }));
    expect(onChange).toHaveBeenLastCalledWith("friends");
    unmount();
    renderSocial(<AppVisibility value="private" kipitid="friends" own onChange={onChange} />);
    await userEvent.click(screen.getByText("Everyone"));
    expect(onChange).toHaveBeenLastCalledWith("public");
    await userEvent.click(screen.getByRole("switch"));
    expect(onChange).toHaveBeenLastCalledWith(null);
  });

  it("says kipitid can still make stricter what a link kept, until the person picks it", async () => {
    const onChange = vi.fn();
    const { unmount } = renderSocial(<AppVisibility value="friends" kipitid="public" own kept onChange={onChange} />);
    expect(screen.getByRole("switch")).toHaveAccessibleDescription(/Something stricter at kipitid applies here too/);
    await userEvent.click(screen.getByRole("button", { name: "Always use “Friends” here" }));
    expect(onChange).toHaveBeenLastCalledWith("friends");
    unmount();
    renderSocial(<AppVisibility value="friends" kipitid="public" own onChange={onChange} />);
    expect(screen.getByRole("switch")).toHaveAccessibleDescription(/A change at kipitid doesn't alter it/);
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });
});
