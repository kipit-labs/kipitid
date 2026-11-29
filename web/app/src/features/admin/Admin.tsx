import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Navigate, NavLink, Outlet } from "react-router";
import { cn } from "cn";

import { isAdmin } from "@/lib/api";
import { stepUpQuery, useMe } from "@/lib/auth";
import { PageTitle } from "@/features/layout/Layout";

import { StepUp } from "@/features/account/StepUp";
import { EnrollMFA } from "./EnrollMFA";

export { AdminAudit } from "./Audit";
export { AdminInvites } from "./Invites";
export { AdminProviders } from "./Providers";
export { AdminUsers } from "./Users";

/** The admin's pages: people, invites, sign-in providers, the audit log. They need a second factor, passed within the last minutes. */
export function AdminLayout() {
  const { t } = useTranslation();
  const me = useMe();
  const stepUp = useQuery(stepUpQuery).data;
  if (!isAdmin(me)) return <Navigate to="/" replace />;
  if (!me.mfa)
    return (
      <>
        <PageTitle>{t("nav.admin")}</PageTitle>
        <EnrollMFA />
      </>
    );
  const pages = [
    { to: "/admin", label: t("admin.users"), end: true },
    { to: "/admin/invites", label: t("admin.invites"), end: false },
    { to: "/admin/providers", label: t("admin.providers"), end: false },
    { to: "/admin/audit", label: t("admin.audit"), end: false },
  ];
  return (
    <>
      <PageTitle>{t("nav.admin")}</PageTitle>
      <nav aria-label={t("admin.pages")} className="mb-4 max-w-2xl">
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
      {stepUp ? <StepUp description={t("mfa.stepUpDescription")} /> : <Outlet />}
    </>
  );
}
