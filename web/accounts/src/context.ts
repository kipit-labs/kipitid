import { createContext, useContext, type MouseEvent, type ReactNode } from "react";

import type { Fetcher } from "./api.js";
import type { Account } from "./types.gen.js";

/** The app's pages the package links to or goes to. */
export type AccountsPaths = {
  /** The sign-in page, and where the other signed-out pages lead back to. */
  signIn: string;
  register: string;
  forgotPassword: string;
  /** Where a sign-in, a sign-up and the first admin's setup land: the account page, or the app's home. */
  home: string;
  invites: string;
  /** The app's audit log, and a person's events in it; none, no link. */
  audit?: (email?: string) => string;
};

export const defaultPaths: AccountsPaths = {
  signIn: "/",
  register: "/register",
  forgotPassword: "/forgot-password",
  home: "/",
  invites: "/admin/invites",
};

/** The home provider (accounts.Options.Home): its name, its sign-in (client.StartPath), and the page where its
 * accounts change how they sign in. */
export type HomeProvider = { name: string; start: string; account?: string };

/** A signed-in page of the package's (account, members, invites, the admin gate): its title block's parts and its
 * content. */
export type AccountsPageParts = { title: string; description?: string; actions?: ReactNode; children?: ReactNode };

export type AccountsConfig = {
  /** The app's name, in sentences such as "Passkeys need kipitfit at its address over HTTPS". */
  appName: string;
  /** Over the signed-out pages' card: the app's logo and name; its name alone without. */
  logo?: ReactNode;
  /** The app's pages, where they aren't the defaults (/, /register, /forgot-password, /admin/invites). */
  paths?: Partial<AccountsPaths>;
  /** The router's navigate: links and the pages after a sign-in change page without a reload. */
  navigate?: (href: string, options?: { replace?: boolean }) => void;
  /**
   * Makes the package's requests instead of its own fetch, e.g. so they throw the app's error class. Gets the full
   * URL; a failure throws an error with the HTTP `status` (and `code`, `params`) of the app's error JSON.
   */
  fetcher?: Fetcher;
  /** Where the browser goes once signed in, asked when a sign-in succeeds: a full page load. None stays in the app. */
  afterSignIn?: () => string | null | undefined;
  /** The home provider: its button on the sign-in page, and where an admin of its signs in again when it asks. */
  home?: HomeProvider;
  /** Overrides State.atProvider (the signed-in account signs in at the home provider alone: no password, passkey or
   * authenticator app here); the state says by default. */
  atProvider?: boolean;
  /** false when the app serves no outside providers (accountshttp.Options.ProvidersOff): no linked providers. */
  providers?: boolean;
  /** false when the app has no usernames (accounts.Options.Usernames). */
  usernames?: boolean;
  /** What each scope lets an AI agent do, in the person's language, for an app with an MCP server
   * (accountshttp.Options.Agents): { read: "See your spending" }. None: no connected agents on the account page. */
  agentScopes?: Record<string, string>;
  /** Where an account's picture is, undefined without one: over the generated avatar on the account page and the
   * admin's people. person is the app's own user JSON, picture the version it gives there. */
  picture?: (person: Account & { picture?: string }) => string | undefined;
  /** Lays out the signed-in pages, e.g. under the app's top bar with the title in it. Default: the kit's PageHeader
   * over the content. */
  page?: (parts: AccountsPageParts) => ReactNode;
  /** Called with the language the person picks on the account page, once saved: the app switches to it. */
  onLanguage?: (lng: string) => void;
};

export const AccountsContext = createContext<AccountsConfig | null>(null);

export function useAccounts(): AccountsConfig {
  const config = useContext(AccountsContext);
  if (!config) throw new Error("@kipit-labs/accounts: wrap the app in <AccountsProvider>");
  return config;
}

export function usePaths(): AccountsPaths {
  return { ...defaultPaths, ...useAccounts().paths };
}

/** Goes to href: through navigate when there is one, else a page load. */
export function useGo() {
  const { navigate } = useAccounts();
  return (href: string, options?: { replace?: boolean }) => {
    if (navigate) navigate(href, options);
    else if (options?.replace) window.location.replace(href);
    else window.location.assign(href);
  };
}

/** href and onClick for a link: a plain left click goes through navigate when there is one. */
export function useLink(href: string) {
  const { navigate } = useAccounts();
  return {
    href,
    onClick: (e: MouseEvent<HTMLAnchorElement>) => {
      if (!navigate || e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      e.preventDefault();
      navigate(href);
    },
  };
}
