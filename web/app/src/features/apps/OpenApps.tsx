import { useQuery } from "@tanstack/react-query";
import { AppWindow } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Link, useLocation } from "react-router";
import { Button } from "@kipit-labs/kipitidy/button";
import { EmptyState } from "@kipit-labs/kipitidy/empty-state";
import { LinkCard } from "@kipit-labs/kipitidy/link-card";
import { PageHeader } from "@kipit-labs/kipitidy/page-header";
import { ListState } from "@kipit-labs/accounts";

import { ToAccount } from "@/features/account/Account";
import { api, isAdmin } from "@/lib/api";
import { hostOf } from "@/lib/apps";
import { useMe } from "@/lib/auth";

import { AppLogo } from "./AppLogo";

/** The home page: the apps the person may sign in to, each opening where it lives. */
export function OpenApps() {
  const { t } = useTranslation();
  const me = useMe();
  const { search } = useLocation();
  const apps = useQuery({ queryKey: ["open-apps"], queryFn: api.openApps });
  // The account page was here: an app may still link to it as /?from=<client_id>.
  if (new URLSearchParams(search).has("from")) return <ToAccount />;
  return (
    <div className="space-y-6">
      <PageHeader title={t("openApps.title")} />
      <ListState query={apps} rows={2} />
      {apps.data?.length === 0 && (
        <EmptyState
          icon={AppWindow}
          title={t("openApps.none")}
          description={t(isAdmin(me) ? "openApps.noneAdmin" : "openApps.noneHint")}
          action={
            isAdmin(me) && (
              <Button asChild>
                <Link to="/admin/apps">{t("admin.apps")}</Link>
              </Button>
            )
          }
        />
      )}
      {!!apps.data?.length && (
        <ul aria-label={t("openApps.title")} className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
          {apps.data.map((a) => (
            <li key={a.id} className="min-w-0">
              <LinkCard href={a.url} className="h-full flex-col items-start gap-3.5">
                <AppLogo app={a} />
                <span className="w-full min-w-0">
                  <span className="line-clamp-2 font-medium wrap-anywhere">{a.name}</span>
                  <span className="block truncate text-xs text-muted-foreground">{hostOf(a.url)}</span>
                </span>
              </LinkCard>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
