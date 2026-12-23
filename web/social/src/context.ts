import { createContext, useContext, type MouseEvent } from "react";
import { useTranslation } from "react-i18next";

import { request } from "./api.js";
import type { Person } from "./types.gen.js";

/** Something the viewer changed, for the app to refetch what it shows of it (a feed, an item's counts). */
export type SocialChange =
  | { type: "friend" | "block"; personId: string }
  | { type: "kudos" | "comment"; path: string };

export type SocialConfig = {
  /** Where the social routes are mounted, e.g. "/api/social". */
  apiBase: string;
  /** The app's name, in sentences such as "Sign in to kipitrek to comment". */
  appName: string;
  /** The link to a person's profile in the app. */
  href: (person: Person) => string;
  /** The signed-in viewer's id; undefined when signed out. */
  viewerId?: string;
  /** Where signing in happens; without it, signed-out viewers get no sign-in link. */
  signInHref?: string;
  /** The router's navigate: links then change page without a reload. */
  navigate?: (href: string) => void;
  /** Called after each change the viewer makes. */
  onChange?: (change: SocialChange) => void;
  /**
   * Makes the package's requests instead of its own fetch, e.g. so they throw the app's error class. Gets the full
   * URL; a failure throws an error with the HTTP `status` (and `code`, `params`) of the app's error JSON.
   */
  fetcher?: <T>(url: string, init: RequestInit) => Promise<T>;
  /** The name to show for a person; defaults to theirs, or "No name". */
  displayName?: (person: Person) => string;
};

export const SocialContext = createContext<SocialConfig | null>(null);

export function useSocial(): SocialConfig {
  const config = useContext(SocialContext);
  if (!config) throw new Error("@kipit-labs/social: wrap the app in <SocialProvider>");
  return config;
}

/** href and onClick for a link: a plain left click goes through navigate when there is one. */
export function useLink(href: string) {
  const { navigate } = useSocial();
  return {
    href,
    onClick: (e: MouseEvent<HTMLAnchorElement>) => {
      if (!navigate || e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      e.preventDefault();
      navigate(href);
    },
  };
}

/** The person with the name to show: the app's displayName, else theirs, else "No name". */
export function useNamed() {
  const { t } = useTranslation("social");
  const { displayName } = useSocial();
  return (p: Person): Person => ({ ...p, name: displayName ? displayName(p) : p.name || t("person.noName") });
}

/** Where a person's picture is (`PersonAvatar`'s and `PersonRow`'s `src`), undefined without one: for the app's own
 * lists too. The app serves it with socialhttp.Options.Picture. */
export function usePicture() {
  const { apiBase } = useSocial();
  return (p: Person): string | undefined =>
    p.picture ? `${apiBase}/people/${encodeURIComponent(p.id)}/picture?v=${encodeURIComponent(p.picture)}` : undefined;
}

/** "Not on <appName> yet" for a person of the world who hasn't joined the app, else undefined: for the app's pickers too. */
export function useNotJoined() {
  const { t } = useTranslation("social");
  const { appName } = useSocial();
  return (p: Person): string | undefined => (p.joined === false ? t("person.notJoined", { app: appName }) : undefined);
}

/** The app's fetcher, else the package's. */
export function useRequest() {
  return useSocial().fetcher ?? request;
}
