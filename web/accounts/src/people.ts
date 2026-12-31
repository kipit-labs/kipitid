import type { Account } from "./types.gen.js";

export const isAdmin = (u: Pick<Account, "groups">) => u.groups.includes("admin");

/** Refused here: banned by this app, or by the home provider. */
export const isBanned = (u: Pick<Account, "bannedAt" | "bannedAtProvider">) => !!u.bannedAt || !!u.bannedAtProvider;

/** Those whose name or email holds every word of search, case and accents aside. */
export function searchPeople<P extends { name?: string; email: string }>(people: P[], search: string): P[] {
  const words = fold(search).split(/\s+/).filter(Boolean);
  return people.filter((p) => words.every((w) => fold(`${p.name ?? ""} ${p.email}`).includes(w)));
}

/** The people as the admin's page groups them, each in one group: a banned admin is among the banned. */
export function groupPeople<U extends Account>(users: U[]) {
  const banned = users.filter(isBanned);
  const others = users.filter((u) => !isBanned(u));
  return { admins: others.filter(isAdmin), members: others.filter((u) => !isAdmin(u)), banned };
}

/** Admins without a second factor: they can't open the admin pages until they add one. A home account's is the
 * provider's, which says at each sign-in whether it passed: never listed here. */
export const adminsWithoutMFA = <U extends Account>(users: U[]) => users.filter((u) => isAdmin(u) && !u.mfa && !u.atProvider);

const fold = (s: string) => s.normalize("NFD").replace(/\p{Diacritic}/gu, "").toLowerCase();
