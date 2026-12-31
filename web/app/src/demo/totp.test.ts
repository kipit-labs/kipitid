import { expect, test } from "vitest";

import { totp } from "./totp";

// RFC 6238's SHA-1 vectors, their last six digits.
test.each([
  [59, "287082"],
  [1111111109, "081804"],
  [20000000000, "353130"],
])("at %i seconds the code is %s", async (seconds, code) => {
  expect(await totp("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", seconds * 1000)).toBe(code);
});
