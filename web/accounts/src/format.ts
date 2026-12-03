const relativeUnits: [Intl.RelativeTimeFormatUnit, number][] = [
  ["year", 365 * 24 * 3600],
  ["month", 30 * 24 * 3600],
  ["week", 7 * 24 * 3600],
  ["day", 24 * 3600],
  ["hour", 3600],
  ["minute", 60],
];

/** How long ago iso was in lng, e.g. "5 minutes ago"; under a minute is justNow. */
export function formatRelative(iso: string, lng: string, justNow: string, now = Date.now()): string {
  const seconds = (new Date(iso).getTime() - now) / 1000;
  for (const [unit, size] of relativeUnits) {
    if (Math.abs(seconds) >= size) return new Intl.RelativeTimeFormat(lng, { numeric: "auto" }).format(Math.round(seconds / size), unit);
  }
  return justNow;
}

/** A date and time in lng, e.g. "Nov 29, 2026, 12:00 PM". */
export function formatDateTime(iso: string, lng: string): string {
  return new Intl.DateTimeFormat(lng, { dateStyle: "medium", timeStyle: "short" }).format(new Date(iso));
}

/** A date in lng, e.g. "Nov 29, 2026". */
export function formatDate(iso: string, lng: string): string {
  return new Intl.DateTimeFormat(lng, { dateStyle: "medium" }).format(new Date(iso));
}
