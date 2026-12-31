/** The values an admin typed in a list's fields, trimmed, the empty ones dropped. */
export const filled = (values: string[]): string[] => values.map((v) => v.trim()).filter(Boolean);

/** Where a URI goes, to tell apps apart at a glance; the URI itself when it doesn't parse. */
export function hostOf(uri: string): string {
  try {
    return new URL(uri).host || uri;
  } catch {
    return uri;
  }
}

/** Which of the kipit apps (known) this one is, by its id, `<app>` or `<app>-2` as kipitiny makes them, or its name. */
export function kipitApp({ id, name }: { id: string; name: string }, known: string[]): string | undefined {
  return known.find((k) => id === k || id.startsWith(`${k}-`) || name.toLowerCase() === k);
}
