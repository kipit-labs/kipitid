import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { CommentsPanel } from "./comments-panel.js";
import { mockApi, renderSocial } from "./test/render.js";
import type { Comment } from "./types.gen.js";

const path = "/api/hikes/42";
const comment = (id: string, author: string, body: string): Comment => ({
  id,
  author: { id: author, name: author.toUpperCase() },
  body,
  createdAt: "2026-05-01T10:00:00Z",
});

describe("CommentsPanel", () => {
  it("lists comments with their author, marking the item's owner", async () => {
    mockApi({ [`GET ${path}/comments`]: { json: [comment("1", "ana", "Nice one"), comment("2", "bo", "Thanks")] } });
    renderSocial(<CommentsPanel path={path} ownerId="bo" />);
    const items = within(await screen.findByRole("list", { name: "Comments" })).getAllByRole("listitem");
    expect(items[0]).toHaveTextContent("Nice one");
    expect(within(items[0]).getByRole("link", { name: "ANA" })).toHaveAttribute("href", "/u/ana");
    expect(within(items[1]).getByText("Author")).toBeInTheDocument();
    expect(within(items[1]).getByText(/2026/)).toHaveAttribute("datetime", "2026-05-01T10:00:00Z");
  });

  it("posts with Enter, keeps Shift+Enter for a new line, and clears the box", async () => {
    let list: Comment[] = [];
    const calls = mockApi({
      [`GET ${path}/comments`]: () => ({ json: list }),
      [`POST ${path}/comments`]: (body) => {
        const c = comment("1", "me", (body as { body: string }).body);
        list = [c];
        return { status: 201, json: c };
      },
    });
    const { onChange } = renderSocial(<CommentsPanel path={path} ownerId="ana" />);
    expect(await screen.findByText("No comments yet.")).toBeInTheDocument();
    const box = screen.getByRole("textbox", { name: "Add a comment" });
    await userEvent.type(box, "Great{Shift>}{Enter}{/Shift}hike{Enter}");
    expect(calls.find((c) => c.method === "POST")?.body).toEqual({ body: "Great\nhike" });
    expect(await screen.findByRole("list", { name: "Comments" })).toHaveTextContent("Great hike");
    expect(box).toHaveValue("");
    expect(onChange).toHaveBeenCalledWith({ type: "comment", path });
  });

  it("shows the translated error under the box and keeps the draft", async () => {
    mockApi({
      [`GET ${path}/comments`]: { json: [] },
      [`POST ${path}/comments`]: {
        status: 400,
        json: { error: "a comment is at most 1000 characters", code: "comment_too_long", params: { max: 1000 } },
      },
    });
    renderSocial(<CommentsPanel path={path} ownerId="ana" />, {}, "fr");
    const box = await screen.findByRole("textbox", { name: "Ajouter un commentaire" });
    await userEvent.type(box, "Trop long");
    await userEvent.click(screen.getByRole("button", { name: "Publier" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Un commentaire fait au plus 1000 caractères.");
    expect(box).toHaveValue("Trop long");
  });

  it("lets the author or the item's owner delete a comment, and no one else", async () => {
    const all = [comment("1", "me", "Mine"), comment("2", "bo", "Theirs")];
    const calls = mockApi({
      [`GET ${path}/comments`]: { json: all },
      [`DELETE ${path}/comments/1`]: { status: 204 },
    });
    const { unmount } = renderSocial(<CommentsPanel path={path} ownerId="ana" />);
    const [mine, theirs] = within(await screen.findByRole("list", { name: "Comments" })).getAllByRole("listitem");
    expect(within(theirs).queryByRole("button", { name: "Delete comment" })).not.toBeInTheDocument();
    await userEvent.click(within(mine).getByRole("button", { name: "Delete comment" }));
    expect(calls.some((c) => c.method === "DELETE" && c.url === `${path}/comments/1`)).toBe(true);
    unmount();
    renderSocial(<CommentsPanel path={path} ownerId="me" />);
    const rows = within(await screen.findByRole("list", { name: "Comments" })).getAllByRole("listitem");
    expect(within(rows[1]).getByRole("button", { name: "Delete comment" })).toBeInTheDocument();
  });

  it("asks a signed-out viewer to sign in instead of the box", async () => {
    mockApi({ [`GET ${path}/comments`]: { json: [comment("1", "ana", "Hi")] } });
    renderSocial(<CommentsPanel path={path} ownerId="ana" />, { viewerId: undefined, signInHref: "/login" });
    expect(await screen.findByRole("link", { name: "Sign in to kipitrek to comment" })).toHaveAttribute("href", "/login");
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Delete comment" })).not.toBeInTheDocument();
  });

  describe("plain, in the app's own container", () => {
    const scrollTo = vi.fn();
    afterEach(() => {
      scrollTo.mockClear();
      delete (Element.prototype as Partial<Element>).scrollTo;
    });

    it("has no card or title, keeps the composer out of the scrolling thread, and shows the newest comment", async () => {
      Element.prototype.scrollTo = scrollTo;
      let list = [comment("1", "ana", "First")];
      mockApi({
        [`GET ${path}/comments`]: () => ({ json: list }),
        [`POST ${path}/comments`]: () => {
          list = [...list, comment("2", "me", "Second")];
          return { status: 201, json: list[1] };
        },
      });
      renderSocial(<CommentsPanel path={path} ownerId="ana" plain className="h-96" />);
      const thread = (await screen.findByRole("list", { name: "Comments" })).parentElement!;
      expect(screen.queryByRole("heading", { name: "Comments" })).not.toBeInTheDocument();
      expect(thread.parentElement).toHaveClass("h-96");
      const box = screen.getByRole("textbox", { name: "Add a comment" });
      expect(thread).not.toContainElement(box);
      expect(scrollTo.mock.contexts.at(-1)).toBe(thread);
      scrollTo.mockClear();
      await userEvent.type(box, "Second{Enter}");
      expect(await screen.findByText("Second")).toBeInTheDocument();
      expect(scrollTo.mock.contexts.at(-1)).toBe(thread);
    });
  });
});
