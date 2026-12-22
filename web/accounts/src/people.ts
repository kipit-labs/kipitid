import type { Account } from "./types.gen.js";

export type PeopleFilter = "all" | "admins" | "banned";

export const isAdmin = (u: Pick<Account, "groups">) => u.groups.includes("admin");

/** Refused here: banned by this app, or by the home provider. */
export const isBanned = (u: Pick<Account, "bannedAt" | "bannedAtProvider">) => !!u.bannedAt || !!u.bannedAtProvider;

/** The people matching filter whose name or email holds every word of search, case and accents aside. */
export function filterPeople<U extends Account>(users: U[], search: string, filter: PeopleFilter): U[] {
  const words = fold(search).split(/\s+/).filter(Boolean);
  return users.filter(
    (u) =>
      (filter === "all" || (filter === "admins" ? isAdmin(u) : isBanned(u))) &&
      words.every((w) => fold(`${u.name} ${u.email}`).includes(w)),
  );
}

/** Admins without a second factor: they can't open the admin pages until they add one. A home account's is the
 * provider's, which says at each sign-in whether it passed: never listed here. */
export const adminsWithoutMFA = <U extends Account>(users: U[]) => users.filter((u) => isAdmin(u) && !u.mfa && !u.atProvider);

const fold = (s: string) => s.normalize("NFD").replace(/\p{Diacritic}/gu, "").toLowerCase();
