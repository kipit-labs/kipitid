import { describe, expect, it } from "vitest";

import { hostOf, parseURIs } from "./apps";

describe("parseURIs", () => {
  it.each([
    ["", []],
    ["https://a.example/cb", ["https://a.example/cb"]],
    ["https://a.example/cb\n\n  https://b.example/cb  ", ["https://a.example/cb", "https://b.example/cb"]],
    ["https://a.example/cb?x=1,2 http://localhost:8080/", ["https://a.example/cb?x=1,2", "http://localhost:8080/"]],
  ])("%j", (text, uris) => expect(parseURIs(text)).toEqual(uris));
});

describe("hostOf", () => {
  it.each([
    ["https://photos.example/oidc/callback", "photos.example"],
    ["http://localhost:8080/cb", "localhost:8080"],
    ["com.example.app:/cb", "com.example.app:/cb"],
    ["not a uri", "not a uri"],
  ])("%j", (uri, host) => expect(hostOf(uri)).toBe(host));
});
