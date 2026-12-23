import { screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { BlockedList } from "./blocked-list.js";
import { CommentsPanel } from "./comments-panel.js";
import { ConnectionsList } from "./connections-list.js";
import { ProfileHeader } from "./profile-header.js";
import { mockApi, renderSocial } from "./test/render.js";

/** The addresses the avatars load: jsdom loads no image. */
function loaded() {
  const urls: string[] = [];
  vi.stubGlobal(
    "Image",
    class extends EventTarget {
      set src(url: string) {
        urls.push(url);
      }
    },
  );
  return urls;
}

afterEach(() => vi.unstubAllGlobals());

const ana = { id: "a/na", name: "Ana", picture: "V1" };
const bo = { id: "bo", name: "Bo" };
const url = "/api/social/people/a%2Fna/picture?v=V1";

describe("pictures", () => {
  it("shows the person's on their profile, none for someone without", () => {
    const urls = loaded();
    for (const user of [ana, bo]) renderSocial(<ProfileHeader profile={{ user, visibility: "public", relation: "none", canView: true }} />);
    expect(urls.every((u) => u === url)).toBe(true);
    expect(urls.length).toBeGreaterThan(0);
  });

  it("shows it among connections, blocked people and comments", async () => {
    mockApi({
      "GET /api/social/connections": { json: { friends: [ana, bo], incoming: [], outgoing: [] } },
      "GET /api/social/blocks": { json: [ana] },
      "GET /api/hikes/h1/comments": { json: [{ id: "c1", author: ana, body: "Nice", createdAt: "2026-12-01T10:00:00Z" }] },
    });
    for (const [page, text] of [
      [() => <ConnectionsList />, "Bo"],
      [() => <BlockedList />, "Ana"],
      [() => <CommentsPanel path="/api/hikes/h1" ownerId="bo" />, "Nice"],
    ] as const) {
      const urls = loaded();
      const { unmount } = renderSocial(page());
      expect((await screen.findAllByText(text)).length).toBeGreaterThan(0);
      await waitFor(() => expect(urls).toContain(url));
      expect(urls.every((u) => u === url)).toBe(true);
      unmount();
    }
  });
});
