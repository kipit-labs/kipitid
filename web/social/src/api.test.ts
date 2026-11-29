import { describe, expect, it, vi } from "vitest";

import { ApiError, request } from "./api.js";

const answer = (res: Response) => vi.stubGlobal("fetch", vi.fn(async () => res));

describe("request", () => {
  it.each([
    ["error", { error: "too long", code: "comment_too_long", params: { max: 1000 }, field: "body" }],
    ["message", { message: "too long", code: "comment_too_long", params: { max: 1000 }, field: "body" }],
  ])("reads the app's error JSON with %s", async (_, json) => {
    answer(new Response(JSON.stringify(json), { status: 400 }));
    const err = await request("/x").catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect(err).toMatchObject({ status: 400, message: "too long", code: "comment_too_long", params: { max: 1000 }, field: "body" });
  });

  it("falls back to the status text on a non-JSON error", async () => {
    answer(new Response("oops", { status: 502, statusText: "Bad Gateway" }));
    await expect(request("/x")).rejects.toMatchObject({ status: 502, message: "Bad Gateway", code: undefined });
  });

  it("returns undefined on a 204 and JSON otherwise", async () => {
    answer(new Response(null, { status: 204 }));
    await expect(request("/x", { method: "DELETE" })).resolves.toBeUndefined();
    answer(new Response(JSON.stringify({ relation: "friends" })));
    await expect(request("/x")).resolves.toEqual({ relation: "friends" });
  });
});
