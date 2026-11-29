import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { renderSocial } from "./test/render.js";
import { VisibilityPicker } from "./visibility-picker.js";

describe("VisibilityPicker", () => {
  it("picks one of three, by mouse or keyboard, and says what the choice means", async () => {
    const onChange = vi.fn();
    renderSocial(<VisibilityPicker value="friends" onChange={onChange} of="profile" />);
    expect(screen.getByRole("group", { name: "Who can see it" })).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "Friends" })).toBeChecked();
    expect(screen.getByText("Your friends see your posts.")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("radio", { name: "Everyone" }));
    expect(onChange).toHaveBeenLastCalledWith("public");
    screen.getByRole("radio", { name: "Friends" }).focus();
    await userEvent.keyboard("{ArrowLeft}");
    expect(screen.getByRole("radio", { name: "Only me" })).toHaveFocus();
    await userEvent.keyboard(" ");
    expect(onChange).toHaveBeenLastCalledWith("private");
  });

  it("words the hint for one item, under the app's legend", () => {
    renderSocial(<VisibilityPicker value="private" onChange={() => {}} of="item" legend="Who sees this hike" />, {}, "fr");
    expect(screen.getByRole("group", { name: "Who sees this hike" })).toBeInTheDocument();
    expect(screen.getByText("Vous seul voyez ceci.")).toBeInTheDocument();
  });
});
