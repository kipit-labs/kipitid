import type { TFunction } from "i18next";
import { HelpCircle, Laptop, Smartphone } from "lucide-react";

import type { SessionView } from "./types.gen.js";
import { describeUserAgent, type Device } from "./user-agent.js";

export const deviceIcons: Record<Device, typeof Laptop> = { desktop: Laptop, mobile: Smartphone, unknown: HelpCircle };

/** The sessions of one device (one browser, one IP), with when it was last used. */
export type SessionGroup = { label: string; device: Device; ip: string; sessions: SessionView[]; current: boolean; lastUsedAt: string };

/** Groups sessions by device and IP: this browser's first, then the most recently used. */
export function groupSessions(sessions: SessionView[], t: TFunction): SessionGroup[] {
  const groups = new Map<string, SessionGroup>();
  for (const s of sessions) {
    const { label, device } = describeUserAgent(s.userAgent, t);
    const key = `${label}\n${s.ip}`;
    const g = groups.get(key) ?? { label, device, ip: s.ip, sessions: [], current: false, lastUsedAt: s.lastUsedAt };
    g.sessions.push(s);
    g.current ||= s.current;
    if (s.lastUsedAt > g.lastUsedAt) g.lastUsedAt = s.lastUsedAt;
    groups.set(key, g);
  }
  return [...groups.values()].sort((a, b) => Number(b.current) - Number(a.current) || b.lastUsedAt.localeCompare(a.lastUsedAt));
}
