import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { KudosButton } from "./kudos-button.js";
import { mockApi, renderSocial } from "./test/render.js";

const path = "/api/hikes/42";

describe("KudosButton", () => {
  it.each([
    [false, "PUT"],
    [true, "DELETE"],
  ])("toggles kudoed=%s with %s and tells the app", async (kudoed, method) => {
    const calls = mockApi({ [`${method} ${path}/kudos`]: { status: 204 } });
    const { onChange } = renderSocial(<KudosButton path={path} kudos={2} kudoed={kudoed} ownerId="ana" />);
    const button = screen.getByRole("button", { name: "2 kudos" });
    expect(button).toHaveAttribute("aria-pressed", String(kudoed));
    await userEvent.click(button);
    expect(calls).toEqual([{ method, url: `${path}/kudos`, body: undefined }]);
    expect(onChange).toHaveBeenCalledWith({ type: "kudos", path });
  });

  it("says when it failed", async () => {
    mockApi({ [`PUT ${path}/kudos`]: { status: 500, json: {} } });
    renderSocial(<KudosButton path={path} kudos={0} kudoed={false} ownerId="ana" />);
    await userEvent.click(screen.getByRole("button", { name: "0 kudos" }));
    expect(await screen.findByText("Couldn't update your kudos.")).toBeInTheDocument();
  });

  it("only counts on your own item or signed out, and shows nothing at zero", () => {
    const { unmount } = renderSocial(<KudosButton path={path} kudos={3} kudoed={false} ownerId="me" />, {}, "fr");
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
    expect(screen.getByText("3 bravos")).toBeInTheDocument();
    unmount();
    renderSocial(<KudosButton path={path} kudos={0} kudoed={false} ownerId="ana" />, { viewerId: undefined });
    expect(screen.queryByText(/kudos/)).not.toBeInTheDocument();
  });
});
