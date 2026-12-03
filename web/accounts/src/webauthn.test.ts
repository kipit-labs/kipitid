import { describe, expect, it } from "vitest";

import { fromB64, toB64 } from "./webauthn.js";

describe("base64url", () => {
  it("round-trips bytes the way WebAuthn JSON carries them: no padding, - and _", () => {
    for (const bytes of [[], [0], [251, 255], [1, 2, 3, 4, 5], Array.from({ length: 32 }, (_, i) => i * 8)]) {
      const s = toB64(new Uint8Array(bytes).buffer);
      expect(s ?? "").toMatch(/^[A-Za-z0-9_-]*$/);
      expect([...fromB64(s ?? "")]).toEqual(bytes);
    }
    expect(toB64(new Uint8Array([251, 255]).buffer)).toBe("-_8");
    expect(toB64(null)).toBeUndefined();
  });
});
