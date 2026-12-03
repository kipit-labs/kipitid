import { describe, expect, it } from "vitest";

import { afterSignIn, appSignOut, pendingAuthRequest, signInAgain } from "./auth";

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

describe("afterSignIn", () => {
  it("completes the app's sign-in that is waiting", () => {
    expect(afterSignIn("?authRequest=a%2Bb")).toBe("/oidc/login?id=a%2Bb");
  });
  it("stays in kipitid otherwise", () => {
    expect(afterSignIn("")).toBeNull();
  });
});

describe("appSignOut", () => {
  it("is an app's end-session request", () => {
    expect(appSignOut("?id_token_hint=x&post_logout_redirect_uri=https%3A%2F%2Fa")).toBe(true);
    expect(appSignOut("?client_id=trail")).toBe(true);
  });
  it("is not a plain visit, even with a query", () => {
    expect(appSignOut("")).toBe(false);
    expect(appSignOut("?lang=fr")).toBe(false);
  });
});
