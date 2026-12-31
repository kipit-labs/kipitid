import { useMutation, useQueryClient } from "@tanstack/react-query";
import { AppWindow, KeyRound, LayoutGrid, LogOut, Paintbrush, ScrollText, UserRound, Users, UsersRound } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Link, Outlet, useLocation } from "react-router";
import { cn } from "cn";
import { AppShell, type AppShellGroup, type AppShellItem } from "@kipit-labs/kipitidy/app-shell";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@kipit-labs/kipitidy/dropdown-menu";
import { PersonAvatar } from "@kipit-labs/kipitidy/person-avatar";
import { SidebarUser } from "@kipit-labs/kipitidy/sidebar-user";
import { useIsMobile } from "@kipit-labs/kipitidy/use-mobile";

import { DemoBanner } from "@/demo/DemoBanner";
import { api, isAdmin } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { pictureURL } from "@/lib/picture";

import { Brand } from "./Logo";

/** The signed-in app: a sidebar from md, a tab bar below it; the account's page in a column, the admin's wider. */
export function Layout() {
  const { t } = useTranslation();
  const me = useMe();
  const { pathname } = useLocation();
  const mobile = useIsMobile();
  const admin = isAdmin(me);
  // Each link is current on its own page only; "/" and "/admin" are prefixes of the others, so never active by prefix.
  // On a phone the tab bar has room for a few: the rest, `tab: false`, is under More.
  const item = (label: string, icon: AppShellItem["icon"], href: string, tab = false): AppShellItem => ({
    label,
    icon,
    href,
    active: href === "/" || href === "/admin" ? pathname === href : pathname.startsWith(href),
    current: pathname === href,
    tab,
  });
  // The sidebar has the account under the person's name, at its foot.
  const account = mobile ? [item(t("nav.account"), UserRound, "/account", true)] : [];
  const nav: AppShellGroup[] = [{ items: [item(t("openApps.nav"), LayoutGrid, "/", true), ...account] }];
  if (admin)
    nav.push(
      {
        label: t("nav.access"),
        fold: true,
        items: [item(t("admin.users"), Users, "/admin", true), item(t("admin.groups"), UsersRound, "/admin/groups"), item(t("admin.audit"), ScrollText, "/admin/audit")],
      },
      { label: t("nav.signIn"), fold: true, items: [item(t("admin.apps"), AppWindow, "/admin/apps"), item(t("admin.providers"), KeyRound, "/admin/providers")] },
      { label: t("nav.system"), fold: true, items: [item(t("admin.branding"), Paintbrush, "/admin/branding")] },
    );
  return (
    <AppShell
      // A phone shows the brand and the menu in its own top bar: More holds pages only.
      nav={nav}
      header={!mobile && <Brand />}
      footer={!mobile && <UserMenu sidebar />}
      moreLabel={t("nav.more")}
      navLabel={t("nav.label")}
      skipLabel={t("nav.skip")}
      renderLink={(item, children) => <Link to={item.href}>{children}</Link>}
    >
      {import.meta.env.MODE === "demo" && <DemoBanner />}
      <header className="flex h-14 shrink-0 items-center justify-between border-b px-4 pt-[env(safe-area-inset-top)] md:hidden">
        <Brand className="px-0" />
        <UserMenu />
      </header>
      <div className={cn("mx-auto w-full flex-1 px-4 py-6 md:px-8 md:py-8", pathname.startsWith("/admin") ? "max-w-6xl" : "max-w-4xl")}>
        <Outlet />
      </div>
    </AppShell>
  );
}

/** The avatar's menu: who is signed in, their account, sign out. In the sidebar its button shows the name and email. */
function UserMenu({ sidebar }: { sidebar?: boolean }) {
  const { t } = useTranslation();
  const me = useMe();
  const qc = useQueryClient();
  const logout = useMutation({ mutationFn: api.logout, onSuccess: () => qc.resetQueries() });
  const items = (
    <>
      <DropdownMenuItem asChild>
        <Link to="/account">
          <UserRound />
          {t("nav.account")}
        </Link>
      </DropdownMenuItem>
      <DropdownMenuSeparator />
      <DropdownMenuItem variant="destructive" onSelect={() => logout.mutate()}>
        <LogOut />
        {t("account.signOut")}
      </DropdownMenuItem>
    </>
  );
  if (sidebar)
    return (
      <SidebarUser person={me} src={pictureURL(me)} detail={me.email} label={`${me.name}, ${t("nav.menu")}`}>
        {items}
      </SidebarUser>
    );
  return (
    <DropdownMenu>
      <DropdownMenuTrigger aria-label={t("nav.menu")} className="rounded-full outline-none focus-visible:ring-3 focus-visible:ring-ring/50">
        <PersonAvatar person={me} src={pictureURL(me)} className="size-8" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="min-w-56">
        <DropdownMenuLabel className="font-normal">
          <span className="block truncate text-sm font-medium text-foreground">{me.name}</span>
          <span className="block truncate text-xs text-muted-foreground">{me.email}</span>
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        {items}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
