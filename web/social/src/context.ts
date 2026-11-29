import { createContext, useContext, type MouseEvent } from "react";
import { useTranslation } from "react-i18next";

import type { Person } from "./types.gen.js";

/** Something the viewer changed, for the app to refetch what it shows of it (a feed, an item's counts). */
export type SocialChange =
  | { type: "friend"; personId: string }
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

/** The person with a name to show, even when they set none. */
export function useNamed() {
  const { t } = useTranslation("social");
  return (p: Person): Person => (p.name ? p : { ...p, name: t("person.noName") });
}
