import { Navigate, Outlet } from "react-router";
import { AdminGate } from "@kipit-labs/accounts";

import { isAdmin } from "@/lib/api";
import { useMe } from "@/lib/auth";

export { Invites as AdminInvites } from "@kipit-labs/accounts";
export { AdminApps } from "./Apps";
export { AdminAudit } from "./Audit";
export { AdminBranding } from "./Branding";
export { AdminGroups } from "./Groups";
export { AdminProviders } from "./Providers";
export { AdminUsers } from "./Users";

/** The admin's pages: people, invites, sign-in providers, apps, the audit log. They need a second factor, passed within the last minutes. */
export function AdminLayout() {
  const me = useMe();
  if (!isAdmin(me)) return <Navigate to="/" replace />;
  return (
    <AdminGate>
      <Outlet />
    </AdminGate>
  );
}
