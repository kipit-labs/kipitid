import { afterEach, describe, expect, it, vi } from "vitest";

import { pictureOfURL, pictureURL, squarePhoto } from "./picture";

afterEach(() => vi.unstubAllGlobals());

describe("pictureURL", () => {
  it("changes with the picture, and is none without one", () => {
    expect(pictureURL({ picture: "A/1" })).toBe("/api/me/picture?v=A%2F1");
    expect(pictureURL({ picture: "" })).toBeFalsy();
    expect(pictureURL({})).toBeUndefined();
  });
});

describe("pictureOfURL", () => {
  it("is someone's, for an admin", () => {
    expect(pictureOfURL({ id: "bo", picture: "A/1" })).toBe("/api/admin/users/bo/picture?v=A%2F1");
    expect(pictureOfURL({ id: "bo", picture: "" })).toBeFalsy();
  });
});

describe("squarePhoto", () => {
  it("says so when the browser can't read the file", async () => {
    vi.stubGlobal("createImageBitmap", vi.fn().mockRejectedValue(new DOMException("no", "InvalidStateError")));
    await expect(squarePhoto(new Blob(["GIF?"]))).rejects.toMatchObject({ code: "invalid_picture" });
  });
});
