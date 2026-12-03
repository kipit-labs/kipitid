import { describe, expect, it } from "vitest";

import { testT } from "./test/t.js";
import type { SessionView } from "./types.gen.js";

import { groupSessions } from "./session-groups.js";

const firefox = "Mozilla/5.0 (X11; Linux x86_64; rv:131.0) Gecko/20100101 Firefox/131.0";
const iphone = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1";
const session = (id: string, userAgent: string, ip: string, lastUsedAt: string, current = false): SessionView => ({
  id,
  userAgent,
  ip,
  createdAt: "2026-11-01T00:00:00Z",
  lastUsedAt,
  expiresAt: "2026-12-31T00:00:00Z",
  current,
});

const t = testT();

describe("groupSessions", () => {
  it("groups by device and IP, this browser first, then the most recent", () => {
    const groups = groupSessions([
      session("a", firefox, "10.0.0.1", "2026-11-20T00:00:00Z"),
      session("b", iphone, "10.0.0.2", "2026-11-28T00:00:00Z"),
      session("c", firefox, "10.0.0.1", "2026-11-25T00:00:00Z"),
      session("d", firefox, "10.0.0.9", "2026-11-10T00:00:00Z", true),
      session("e", iphone, "10.0.0.2", "2026-11-02T00:00:00Z"),
    ], t);
    expect(groups.map((g) => [g.label, g.ip, g.sessions.map((s) => s.id), g.current, g.lastUsedAt])).toEqual([
      ["Firefox on Linux", "10.0.0.9", ["d"], true, "2026-11-10T00:00:00Z"],
      ["Safari on iOS", "10.0.0.2", ["b", "e"], false, "2026-11-28T00:00:00Z"],
      ["Firefox on Linux", "10.0.0.1", ["a", "c"], false, "2026-11-25T00:00:00Z"],
    ]);
    expect(groups[1].device).toBe("mobile");
  });

  it("puts the current session with the others of its device", () => {
    const groups = groupSessions([session("a", firefox, "10.0.0.1", "2026-11-20T00:00:00Z"), session("b", firefox, "10.0.0.1", "2026-11-21T00:00:00Z", true)], t);
    expect(groups).toHaveLength(1);
    expect(groups[0].current).toBe(true);
  });

  it("has none for none", () => {
    expect(groupSessions([], t)).toEqual([]);
  });
});
