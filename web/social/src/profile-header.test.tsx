import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { ProfileHeader } from "./profile-header.js";
import { renderSocial } from "./test/render.js";
import type { Profile } from "./types.gen.js";

const profile = (p: Partial<Profile>): Profile => ({
  user: { id: "ana", name: "Ana" },
  visibility: "public",
  relation: "none",
  canView: true,
  ...p,
});

describe("ProfileHeader", () => {
  it("names the person, with the app's meta and actions and the friend action", () => {
    renderSocial(<ProfileHeader profile={profile({})} meta="Hiking since 2024" actions={<button>Copy link</button>} />);
    expect(screen.getByRole("heading", { level: 2, name: "Ana" })).toBeInTheDocument();
    expect(screen.getByText("Hiking since 2024")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Copy link" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Add friend" })).toBeInTheDocument();
  });

  it.each([
    [{ visibility: "friends", relation: "none" }, "Ana shares posts with friends only."],
    [{ visibility: "friends", relation: "outgoing" }, "Your friend request is waiting for Ana to accept it."],
    [{ visibility: "private", relation: "friends" }, "Ana keeps their posts private."],
  ] as const)("says why posts are hidden: %o", (p, text) => {
    renderSocial(<ProfileHeader profile={profile({ ...p, canView: false })} />);
    expect(screen.getByText(text)).toBeInTheDocument();
  });

  it.each([
    [false, true],
    [true, false],
    [undefined, false],
  ])("says when they haven't joined the app yet: joined %s", (joined, shown) => {
    renderSocial(<ProfileHeader profile={profile({ user: { id: "ana", name: "Ana", joined } })} />, { appName: "kipitfit" });
    expect(screen.queryByText("Not on kipitfit yet") !== null).toBe(shown);
  });

  it("takes the page's heading level and the app's display names", () => {
    renderSocial(<ProfileHeader profile={profile({ user: { id: "ana", name: "" } })} headingLevel={1} />, {
      displayName: (p) => p.name || `hiker ${p.id}`,
    });
    expect(screen.getByRole("heading", { level: 1, name: "hiker ana" })).toBeInTheDocument();
  });

  it("tells you it is you, without a friend action", () => {
    renderSocial(<ProfileHeader profile={profile({ relation: "self", visibility: "private" })} />);
    expect(screen.getByText("This is you.")).toBeInTheDocument();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });
});
