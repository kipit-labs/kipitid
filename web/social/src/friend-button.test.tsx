import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { FriendButton } from "./friend-button.js";
import { mockApi, renderSocial } from "./test/render.js";

const ana = { id: "ana", name: "Ana" };

describe("FriendButton", () => {
  it("sends a request and says so", async () => {
    const calls = mockApi({ "PUT /api/social/friends/ana": { json: { relation: "outgoing" } } });
    const { onChange } = renderSocial(<FriendButton person={ana} relation="none" />);
    await userEvent.click(screen.getByRole("button", { name: "Add friend" }));
    expect(await screen.findByText("Friend request sent")).toBeInTheDocument();
    expect(calls).toEqual([{ method: "PUT", url: "/api/social/friends/ana", body: undefined }]);
    expect(onChange).toHaveBeenCalledWith({ type: "friend", personId: "ana" });
  });

  it("accepts or declines a received request", async () => {
    const calls = mockApi({
      "PUT /api/social/friends/ana": { json: { relation: "friends" } },
      "DELETE /api/social/friends/ana": { status: 204 },
    });
    renderSocial(<FriendButton person={ana} relation="incoming" />);
    await userEvent.click(screen.getByRole("button", { name: "Accept" }));
    expect(await screen.findByText("You are now friends")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Decline" }));
    expect(await screen.findByText("Request declined")).toBeInTheDocument();
    expect(calls.map((c) => c.method)).toEqual(["PUT", "DELETE"]);
  });

  it("cancels a sent request", async () => {
    const calls = mockApi({ "DELETE /api/social/friends/ana": { status: 204 } });
    renderSocial(<FriendButton person={ana} relation="outgoing" />);
    await userEvent.click(screen.getByRole("button", { name: "Cancel request" }));
    expect(await screen.findByText("Request cancelled")).toBeInTheDocument();
    expect(calls).toHaveLength(1);
  });

  it("unfriends only once confirmed", async () => {
    const calls = mockApi({ "DELETE /api/social/friends/ana": { status: 204 } });
    renderSocial(<FriendButton person={ana} relation="friends" />);
    await userEvent.click(screen.getByRole("button", { name: "Unfriend" }));
    const dialog = screen.getByRole("alertdialog", { name: "Unfriend Ana?" });
    await userEvent.click(within(dialog).getByRole("button", { name: "Keep" }));
    expect(calls).toEqual([]);
    await userEvent.click(screen.getByRole("button", { name: "Unfriend" }));
    await userEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Unfriend" }));
    expect(await screen.findByText("Friend removed")).toBeInTheDocument();
    expect(calls).toEqual([{ method: "DELETE", url: "/api/social/friends/ana", body: undefined }]);
  });

  it("shows the translated error code", async () => {
    mockApi({
      "PUT /api/social/friends/ana": { status: 400, json: { error: "you can't befriend yourself", code: "self_friend" } },
    });
    renderSocial(<FriendButton person={ana} relation="none" />, {}, "fr");
    await userEvent.click(screen.getByRole("button", { name: "Ajouter" }));
    expect(await screen.findByText("Vous ne pouvez pas être votre propre ami.")).toBeInTheDocument();
  });

  it("offers signing in when signed out, through the app's navigate", async () => {
    const { navigate } = renderSocial(<FriendButton person={ana} relation="none" />, {
      viewerId: undefined,
      signInHref: "/login",
    });
    const link = screen.getByRole("link", { name: "Sign in to kipitrek to add friends" });
    expect(link).toHaveAttribute("href", "/login");
    await userEvent.click(link);
    expect(navigate).toHaveBeenCalledWith("/login");
  });

  it("shows nothing for yourself, or signed out without a sign-in link", () => {
    const { unmount } = renderSocial(<FriendButton person={ana} relation="self" />);
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
    unmount();
    renderSocial(<FriendButton person={ana} relation="none" />, { viewerId: undefined });
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
  });
});
