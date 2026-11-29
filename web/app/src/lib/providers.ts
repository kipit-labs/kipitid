/** The email domains an admin typed, separated by spaces or commas. */
export const parseDomains = (text: string): string[] => text.split(/[\s,]+/).filter(Boolean);
