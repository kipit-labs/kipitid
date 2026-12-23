import { afterEach, describe, expect, it, vi } from "vitest";

import { pictureURL, squarePhoto } from "./picture";

afterEach(() => vi.unstubAllGlobals());

describe("pictureURL", () => {
  it("changes with the picture, and is none without one", () => {
    expect(pictureURL({ picture: "A/1" })).toBe("/api/me/picture?v=A%2F1");
    expect(pictureURL({ picture: "" })).toBeFalsy();
    expect(pictureURL({})).toBeUndefined();
  });
});

describe("squarePhoto", () => {
  it("says so when the browser can't read the file", async () => {
    vi.stubGlobal("createImageBitmap", vi.fn().mockRejectedValue(new DOMException("no", "InvalidStateError")));
    await expect(squarePhoto(new Blob(["GIF?"]))).rejects.toMatchObject({ code: "invalid_picture" });
  });
});
