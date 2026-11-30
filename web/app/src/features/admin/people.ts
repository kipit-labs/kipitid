import { isAdmin, type User } from "@/lib/api";
import { formatRelative } from "@/lib/format";

export type PeopleFilter = "all" | "admins" | "banned";

/** The people matching filter whose name or email holds every word of search, case and accents aside. */
export function filterPeople(users: User[], search: string, filter: PeopleFilter): User[] {
  const words = fold(search).split(/\s+/).filter(Boolean);
  return users.filter(
    (u) =>
      (filter === "all" || (filter === "admins" ? isAdmin(u) : !!u.bannedAt)) &&
      words.every((w) => fold(`${u.name} ${u.email}`).includes(w)),
  );
}

/** Admins without a second factor: they can't open the admin pages until they add one. */
export const adminsWithoutMFA = (users: User[]) => users.filter((u) => isAdmin(u) && !u.mfa);

const fold = (s: string) => s.normalize("NFD").replace(/\p{Diacritic}/gu, "").toLowerCase();

/** When u last signed in, as "2 days ago"; never when they haven't. */
export const lastSignIn = (u: User, never: string) => (u.lastSignInAt ? formatRelative(u.lastSignInAt) : never);
