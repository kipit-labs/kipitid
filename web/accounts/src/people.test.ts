import { describe, expect, it } from "vitest";

import { adminsWithoutMFA, groupPeople, searchPeople } from "./people.js";
import type { Account } from "./types.gen.js";

const person = (name: string, email: string, more: Partial<Account> = {}): Account => ({
  id: email,
  name,
  email,
  groups: [],
  language: "",
  mfa: false,
  createdAt: "2026-11-01T00:00:00Z",
  ...more,
});

const ana = person("Ana Lefèvre", "ana@b.c", { groups: ["admin"], mfa: true });
const bo = person("Bo", "bo@example.com", { bannedAt: "2026-11-02T00:00:00Z", banReason: "spam" });
const cy = person("Cy", "cy@b.c", { groups: ["admin"] });
const all = [ana, bo, cy];
const eve = person("Eve", "eve@b.c", { atProvider: true, bannedAtProvider: true });

describe("searchPeople", () => {
  it.each<[string, string, Account[]]>([
    ["everyone", "", all],
    ["by name, any case", "BO", [bo]],
    ["by email", "example.com", [bo]],
    ["accents aside", "lefevre", [ana]],
    ["every word", "ana b.c", [ana]],
    ["words in any field", "cy b.c", [cy]],
    ["no match", "zed", []],
    ["spaces only", "   ", all],
  ])("%s", (_, search, want) => {
    expect(searchPeople(all, search)).toEqual(want);
  });

  it("finds an invite, which has an email alone", () => {
    expect(searchPeople([{ email: "new@b.c" }, { email: "old@b.c" }], "new")).toEqual([{ email: "new@b.c" }]);
  });
});

it("puts each person in one group, the banned apart even when admins or banned by the home provider", () => {
  const max = person("Max", "max@b.c", { groups: ["admin"], bannedAt: "2026-11-02T00:00:00Z" });
  const di = person("Di", "di@b.c");
  expect(groupPeople([...all, eve, max, di])).toEqual({ admins: [ana, cy], members: [di], banned: [bo, eve, max] });
});

it("finds the admins without a second factor", () => {
  // di's second factor is the home provider's to ask for.
  const di = person("Di", "di@b.c", { groups: ["admin"], atProvider: true });
  expect(adminsWithoutMFA([...all, di])).toEqual([cy]);
});
