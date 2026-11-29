import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { ConnectionsList } from "./connections-list.js";
import { FriendButton } from "./friend-button.js";
import { renderSocial } from "./test/render.js";

/** An app's own error class, as its retry and error checks know it. */
class AppError extends Error {
  constructor(
    readonly status: number,
    message: string,
    readonly code?: string,
  ) {
    super(message);
  }
}

describe("the app's fetcher", () => {
  it("makes every request, with the full URL and init", async () => {
    const fetcher = vi.fn(async (url: string) => (url.endsWith("/connections") ? { friends: [], incoming: [], outgoing: [] } : { relation: "outgoing" }));
    renderSocial(
      <>
        <ConnectionsList />
        <FriendButton person={{ id: "ana", name: "Ana" }} relation="none" />
      </>,
      { fetcher: fetcher as never },
    );
    expect(await screen.findByText("No friends yet.")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Add friend" }));
    expect(await screen.findByText("Friend request sent")).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledWith("/api/social/connections", {});
    expect(fetcher).toHaveBeenCalledWith("/api/social/friends/ana", { method: "PUT" });
  });

  it("throws the app's errors, which the package reads by their status and code", async () => {
    const fetcher = vi.fn(async () => {
      throw new AppError(400, "you can't befriend yourself", "self_friend");
    });
    renderSocial(<FriendButton person={{ id: "ana", name: "Ana" }} relation="none" />, { fetcher: fetcher as never });
    await userEvent.click(screen.getByRole("button", { name: "Add friend" }));
    expect(await screen.findByText("You can't befriend yourself.")).toBeInTheDocument();
  });
});
