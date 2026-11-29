import { describe, expect, it } from "vitest";

import { parseDomains } from "./providers";

describe("parseDomains", () => {
  it.each([
    ["example.com", ["example.com"]],
    [" a.test, b.test  c.test\n", ["a.test", "b.test", "c.test"]],
    ["", []],
    [" , ", []],
  ])("%j", (text, want) => {
    expect(parseDomains(text)).toEqual(want);
  });
});
