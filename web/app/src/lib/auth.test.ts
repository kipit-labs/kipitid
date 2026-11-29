import { describe, expect, it } from "vitest";

import { pendingAuthRequest, signInAgain } from "./auth";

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

describe("signInAgain", () => {
  it("is when an app asks for a fresh sign-in", () => {
    expect(signInAgain("?authRequest=01JDZ&login=1")).toBe(true);
  });
  it("is not otherwise", () => {
    expect(signInAgain("?authRequest=01JDZ")).toBe(false);
    expect(signInAgain("?login=1")).toBe(false);
    expect(signInAgain("")).toBe(false);
  });
});
