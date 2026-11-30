/** The URIs an admin typed, one per line or separated by spaces; a comma may be part of one. */
export const parseURIs = (text: string): string[] => text.split(/\s+/).filter(Boolean);

/** Where a URI goes, to tell apps apart at a glance; the URI itself when it doesn't parse. */
export function hostOf(uri: string): string {
  try {
    return new URL(uri).host || uri;
  } catch {
    return uri;
  }
}
