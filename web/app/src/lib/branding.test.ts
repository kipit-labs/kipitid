import { describe, expect, it } from "vitest";

import i18n from "@/i18n";

import { applyName, logoURL } from "./branding";

describe("applyName", () => {
  it("names the instance in the strings, kipitid's own when unnamed", () => {
    applyName("Acme ID");
    expect(i18n.t("auth.signOutTitle")).toBe("Sign out of Acme ID?");
    applyName("");
    expect(i18n.t("auth.signOutTitle")).toBe("Sign out of kipitid?");
  });
});

describe("logoURL", () => {
  it.each([
    [{}, "/logo.svg"],
    [{ logo: "ab12" }, "/api/branding/logo?v=ab12"],
  ])("%j", (b, url) => expect(logoURL(b)).toBe(url));
});
