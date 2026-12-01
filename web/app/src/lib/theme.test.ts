import { describe, expect, it } from "vitest";

import { coloursOK, formTheme, presets, sameTheme, themeOf } from "./theme";

const blank = formTheme({});

describe("themeOf", () => {
  it.each([
    [blank, {}],
    // The defaults are kipitid's own: saved as unset, so the kipitid preset stays selected.
    [{ ...blank, radius: "medium", font: "geist", density: "comfortable" }, {}],
    [{ ...blank, radius: "full", font: "serif", density: "compact" }, { radius: "full", font: "serif", density: "compact" }],
    // A colour still being typed isn't one yet.
    [{ ...blank, accent: "#0b53", tint: "#4c566a" }, { tint: "#4c566a" }],
  ])("%j", (form, theme) => expect(JSON.parse(JSON.stringify(themeOf(form)))).toEqual(theme));
});

describe("sameTheme", () => {
  it.each([
    [{}, {}, true],
    [{ accent: "#0b5394" }, { accent: "#0b5394", tint: undefined }, true],
    [{ accent: "#0b5394" }, {}, false],
  ])("%j %j", (a, b, same) => expect(sameTheme(a, b)).toBe(same));

  it("tells every preset apart", () => {
    for (const p of presets) expect(presets.filter((q) => sameTheme(p.theme, q.theme))).toEqual([p]);
  });
});

describe("coloursOK", () => {
  it.each([
    [blank, true],
    [{ ...blank, accent: "#0b5394", tint: "#4c566a" }, true],
    [{ ...blank, accentDark: "#6fa8d" }, false],
    [{ ...blank, tint: "grey" }, false],
  ])("%j", (form, ok) => expect(coloursOK(form)).toBe(ok));
});

describe("formTheme", () => {
  it("round-trips a saved theme", () => {
    for (const p of presets) expect(sameTheme(themeOf(formTheme(p.theme)), p.theme)).toBe(true);
  });
});
