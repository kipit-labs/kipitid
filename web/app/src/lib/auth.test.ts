import { describe, expect, it } from "vitest";

import { externalError, pendingAuthRequest, signInAgain } from "./auth";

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

describe("externalError", () => {
  it("reads the code of a failed provider sign-in, and the address without it", () => {
    expect(externalError("?authRequest=01JDZ&external_error=external_not_linked")).toEqual({ code: "external_not_linked", search: "?authRequest=01JDZ" });
    expect(externalError("?external_error=provider_refused")).toEqual({ code: "provider_refused", search: "" });
  });
  it("is null otherwise", () => {
    expect(externalError("?authRequest=01JDZ")).toEqual({ code: null, search: "?authRequest=01JDZ" });
    expect(externalError("")).toEqual({ code: null, search: "" });
  });
});
