import { describe, expect, it } from "vitest";

import i18n from "@/i18n";

import type { Branding } from "./api";
import { applyName, brandStyle, logoURL } from "./branding";

describe("brandStyle", () => {
  it.each([
    [{}, ""],
    // A light accent alone leaves the dark theme kipitid's: no colour reads well in both.
    [{ accent: "#0b5394" }, ":root:not(.dark){--primary:#0b5394;--ring:#0b5394}"],
    [{ accentDark: "#6fa8dc" }, ".dark{--primary:#6fa8dc;--ring:#6fa8dc}"],
    [{ accent: "#0b5394", accentDark: "#6fa8dc" }, ":root:not(.dark){--primary:#0b5394;--ring:#0b5394}.dark{--primary:#6fa8dc;--ring:#6fa8dc}"],
    [{ radius: "full", font: "serif", density: "compact" }, ":root{--radius:1.25rem;--app-font:ui-serif, Georgia, Cambria, 'Times New Roman', serif;--spacing:0.22rem}"],
    [
      { tint: "#4c566a" },
      ":root:not(.dark){--background:color-mix(in oklab, #4c566a 3%, white);--card:color-mix(in oklab, #4c566a 1%, white);" +
        "--popover:color-mix(in oklab, #4c566a 1%, white);--sidebar:color-mix(in oklab, #4c566a 6%, white);--muted:color-mix(in oklab, #4c566a 8%, oklch(0.97 0 0));" +
        "--secondary:color-mix(in oklab, #4c566a 8%, oklch(0.97 0 0));--accent:color-mix(in oklab, #4c566a 8%, oklch(0.97 0 0));" +
        "--sidebar-accent:color-mix(in oklab, #4c566a 10%, oklch(0.97 0 0));" +
        "--border:color-mix(in oklab, #4c566a 12%, oklch(0.922 0 0));--input:color-mix(in oklab, #4c566a 12%, oklch(0.922 0 0));" +
        "--sidebar-border:color-mix(in oklab, #4c566a 12%, oklch(0.922 0 0))}" +
        ".dark{--background:color-mix(in oklab, #4c566a 7%, oklch(0.145 0 0));--card:color-mix(in oklab, #4c566a 8%, oklch(0.205 0 0));" +
        "--popover:color-mix(in oklab, #4c566a 8%, oklch(0.205 0 0));--sidebar:color-mix(in oklab, #4c566a 8%, oklch(0.205 0 0));--muted:color-mix(in oklab, #4c566a 10%, oklch(0.269 0 0));" +
        "--secondary:color-mix(in oklab, #4c566a 10%, oklch(0.269 0 0));--accent:color-mix(in oklab, #4c566a 10%, oklch(0.269 0 0));" +
        "--sidebar-accent:color-mix(in oklab, #4c566a 10%, oklch(0.269 0 0));" +
        "--border:color-mix(in oklab, #4c566a 12%, oklch(0.275 0 0));--input:color-mix(in oklab, #4c566a 12%, oklch(0.31 0 0));" +
        "--sidebar-border:color-mix(in oklab, #4c566a 12%, oklch(0.275 0 0))}",
    ],
    // Never anything but a colour or a known choice, whatever comes.
    // Branding's types don't hold for what the server sends.
    [{ accent: "red", accentDark: "#fff}body{display:none", tint: "#fff;}", radius: "huge", font: "x}*{", density: "airy" }, ""],
  ])("%j", (b, css) => expect(brandStyle(b as Branding)).toBe(css));
});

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
