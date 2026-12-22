import { describe, expect, it } from "vitest";

import { adminsWithoutMFA, filterPeople, type PeopleFilter } from "./people.js";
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

describe("filterPeople", () => {
  it.each<[string, string, PeopleFilter, Account[]]>([
    ["everyone", "", "all", all],
    ["admins", "", "admins", [ana, cy]],
    ["banned", "", "banned", [bo]],
    ["by name, any case", "BO", "all", [bo]],
    ["by email", "example.com", "all", [bo]],
    ["accents aside", "lefevre", "all", [ana]],
    ["every word", "ana b.c", "all", [ana]],
    ["words in any field", "cy b.c", "all", [cy]],
    ["no match", "zed", "all", []],
    ["search and filter", "b.c", "admins", [ana, cy]],
    ["spaces only", "   ", "banned", [bo]],
  ])("%s", (_, search, filter, want) => {
    expect(filterPeople(all, search, filter)).toEqual(want);
  });
});

it("finds who the home provider banned among the banned", () => {
  expect(filterPeople([...all, eve], "", "banned")).toEqual([bo, eve]);
});

it("finds the admins without a second factor", () => {
  // di's second factor is the home provider's to ask for.
  const di = person("Di", "di@b.c", { groups: ["admin"], atProvider: true });
  expect(adminsWithoutMFA([...all, di])).toEqual([cy]);
});
