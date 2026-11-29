import { describe, expect, it } from "vitest";

import { pendingAuthRequest } from "./auth";

describe("pendingAuthRequest", () => {
  it("reads the app sign-in kipitid sent the browser here for", () => {
    expect(pendingAuthRequest("?authRequest=01JDZ")).toBe("01JDZ");
    expect(pendingAuthRequest("?x=1&authRequest=a%2Bb")).toBe("a+b");
  });
  it("is null on a plain visit", () => {
    expect(pendingAuthRequest("")).toBeNull();
    expect(pendingAuthRequest("?authrequest=nope")).toBeNull();
  });
});
