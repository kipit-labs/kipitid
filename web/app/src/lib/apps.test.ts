import { describe, expect, it } from "vitest";

import { filled, hostOf } from "./apps";

describe("filled", () => {
  it.each([
    [[], []],
    [["https://a.example/cb"], ["https://a.example/cb"]],
    // A field cleared but not yet left, and spaces around a pasted one.
    [["https://a.example/cb", "", "  https://b.example/cb  "], ["https://a.example/cb", "https://b.example/cb"]],
    [["https://a.example/cb?x=1,2"], ["https://a.example/cb?x=1,2"]],
  ])("%j", (values, want) => expect(filled(values)).toEqual(want));
});

describe("hostOf", () => {
  it.each([
    ["https://photos.example/oidc/callback", "photos.example"],
    ["http://localhost:8080/cb", "localhost:8080"],
    ["com.example.app:/cb", "com.example.app:/cb"],
    ["not a uri", "not a uri"],
  ])("%j", (uri, host) => expect(hostOf(uri)).toBe(host));
});
