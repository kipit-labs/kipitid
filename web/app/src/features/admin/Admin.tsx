import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Navigate, Outlet } from "react-router";
import { PageHeader } from "@kipit-labs/kipitidy/page-header";

import { isAdmin } from "@/lib/api";
import { stepUpQuery, useMe } from "@/lib/auth";

import { StepUp } from "@/features/account/StepUp";
import { EnrollMFA } from "./EnrollMFA";

export { AdminApps } from "./Apps";
export { AdminAudit } from "./Audit";
export { AdminInvites } from "./Invites";
export { AdminBranding } from "./Branding";
export { AdminProviders } from "./Providers";
export { AdminUsers } from "./Users";

/** The admin's pages: people, invites, sign-in providers, apps, the audit log. They need a second factor, passed within the last minutes. */
export function AdminLayout() {
  const { t } = useTranslation();
  const me = useMe();
  const stepUp = useQuery(stepUpQuery).data;
  if (!isAdmin(me)) return <Navigate to="/" replace />;
  if (!me.mfa) return <EnrollMFA />;
  if (stepUp)
    return (
      <div className="max-w-2xl space-y-6">
        <PageHeader title={t("nav.admin")} />
        <StepUp description={t("mfa.stepUpDescription")} />
      </div>
    );
  return <Outlet />;
}
