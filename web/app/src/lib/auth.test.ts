import { describe, expect, it } from "vitest";

import { appSignOut, externalError, forgetLinkToken, linkToken, pendingAuthRequest, signInAgain } from "./auth";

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

describe("linkToken", () => {
  const store = () => {
    const m = new Map<string, string>();
    return {
      getItem: (k: string) => m.get(k) ?? null,
      setItem: (k: string, v: string) => void m.set(k, v),
      removeItem: (k: string) => void m.delete(k),
    };
  };
  it("reads the fragment, and finds it again once the fragment is gone (a reload)", () => {
    const s = store();
    expect(linkToken("#token=a%2Bb", s, "/invite")).toBe("a+b");
    expect(linkToken("", s, "/invite")).toBe("a+b");
    expect(linkToken("", s, "/reset-password")).toBe("");
  });
  it("is forgotten once used, for its page only", () => {
    const s = store();
    linkToken("#token=invite", s, "/invite");
    linkToken("#token=reset", s, "/reset-password");
    forgetLinkToken(s, "/invite");
    expect(linkToken("", s, "/invite")).toBe("");
    expect(linkToken("", s, "/reset-password")).toBe("reset");
    forgetLinkToken(undefined, "/invite");
    forgetLinkToken({ removeItem: () => { throw new Error("blocked"); } }, "/invite");
  });
  it("prefers a new link to the kept one", () => {
    const s = store();
    linkToken("#token=old", s, "/invite");
    expect(linkToken("#token=new", s, "/invite")).toBe("new");
    expect(linkToken("", s, "/invite")).toBe("new");
  });
  it("works without storage, or with storage that throws", () => {
    expect(linkToken("#token=t", undefined, "/invite")).toBe("t");
    expect(linkToken("", undefined, "/invite")).toBe("");
    const broken = { getItem: () => { throw new Error("blocked"); }, setItem: () => { throw new Error("blocked"); } };
    expect(linkToken("#token=t", broken, "/invite")).toBe("t");
    expect(linkToken("", broken, "/invite")).toBe("");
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
