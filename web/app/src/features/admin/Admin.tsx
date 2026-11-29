import { useTranslation } from "react-i18next";
import { Navigate, NavLink, Outlet } from "react-router";
import { cn } from "cn";

import { isAdmin } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { PageTitle } from "@/features/layout/Layout";

export { AdminAudit } from "./Audit";
export { AdminInvites } from "./Invites";
export { AdminUsers } from "./Users";

/** The admin's pages: people, invites, the audit log. */
export function AdminLayout() {
  const { t } = useTranslation();
  const me = useMe();
  if (!isAdmin(me)) return <Navigate to="/" replace />;
  const pages = [
    { to: "/admin", label: t("admin.users"), end: true },
    { to: "/admin/invites", label: t("admin.invites"), end: false },
    { to: "/admin/audit", label: t("admin.audit"), end: false },
  ];
  return (
    <>
      <PageTitle>{t("nav.admin")}</PageTitle>
      <nav aria-label={t("admin.pages")} className="mb-4">
        <ul className="flex w-full rounded-lg bg-muted p-[3px]">
          {pages.map((p) => (
            <li key={p.to} className="flex-1">
              <NavLink
                to={p.to}
                end={p.end}
                className={({ isActive }) =>
                  cn("block rounded-md px-2 py-1.5 text-center text-sm text-muted-foreground", isActive && "bg-background font-medium text-foreground shadow-sm")
                }
              >
                {p.label}
              </NavLink>
            </li>
          ))}
        </ul>
      </nav>
      <Outlet />
    </>
  );
}
