import { useTranslation } from "react-i18next";
import { NavLink, Outlet } from "react-router";
import { cn } from "cn";
import { PersonAvatar } from "@kipit-labs/kipitidy/person-avatar";

import { isAdmin } from "@/lib/api";
import { useMe } from "@/lib/auth";

/** The signed-in app: a header with the logo and the pages, over one column sized for a phone. */
export function Layout() {
  const { t } = useTranslation();
  const me = useMe();
  const links = [{ to: "/", label: t("nav.account"), end: true }, ...(isAdmin(me) ? [{ to: "/admin", label: t("nav.admin"), end: false }] : [])];
  return (
    <div className="flex min-h-svh flex-col">
      <header className="border-b bg-background/95 pt-[env(safe-area-inset-top)] backdrop-blur">
        <div className="mx-auto flex h-14 max-w-2xl items-center gap-3 px-4">
          <span className="flex items-center gap-2 font-heading font-semibold">
            <img src="/logo.svg" alt="" className="size-7" />
            kipitid
          </span>
          <nav aria-label={t("nav.label")} className="ml-auto">
            <ul className="flex items-center gap-1">
              {links.map((l) => (
                <li key={l.to}>
                  <NavLink
                    to={l.to}
                    end={l.end}
                    className={({ isActive }) =>
                      cn("rounded-lg px-3 py-2 text-sm text-muted-foreground transition-colors hover:bg-muted", isActive && "font-medium text-foreground")
                    }
                  >
                    {l.label}
                  </NavLink>
                </li>
              ))}
            </ul>
          </nav>
          <PersonAvatar person={me} className="size-8" />
        </div>
      </header>
      <main className="mx-auto w-full max-w-2xl flex-1 px-4 pt-6 pb-[max(1.5rem,env(safe-area-inset-bottom))]">
        <Outlet />
      </main>
    </div>
  );
}

/** The page's heading. */
export function PageTitle({ children }: { children: React.ReactNode }) {
  return <h1 className="mb-4 font-heading text-2xl font-semibold">{children}</h1>;
}
