import { useQuery } from "@tanstack/react-query";
import { ArrowLeft } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Navigate, useLocation, useSearchParams } from "react-router";
import { AccountPage, Setting, useErrorToast, useUpdateMe } from "@kipit-labs/accounts";
import { VisibilityPicker } from "@kipit-labs/social";
import { Button } from "@kipit-labs/kipitidy/button";
import { Segmented, SegmentedItem } from "@kipit-labs/kipitidy/segmented";

import { api, type User } from "@/lib/api";
import { appsQuery, authQuery, useMe } from "@/lib/auth";

import { Apps } from "./Apps";
import { Picture } from "./Picture";

/** The signed-in person's own account, from the accounts package: kipitid adds the way back to an app, what kipit
 * apps share (unit, visibility) and the apps the person let in. */
export function Account() {
  const { t } = useTranslation();
  const me = useMe();
  // A username change warns of the apps that know the person by it.
  const apps = useQuery({ ...appsQuery, enabled: !!me.username }).data ?? [];
  return (
    <AccountPage
      before={
        <>
          <BackToApp />
          <AdminNoMFA />
        </>
      }
      profile={
        <>
          <Picture />
          <Shared />
        </>
      }
      aside={<Apps />}
      usernameWarning={apps.length ? t("account.usernameConfirmApps", { apps: apps.map((a) => a.name).join(", ") }) : undefined}
    />
  );
}

/** Any path the app doesn't have is the account page, its query kept (?from=<client_id>). */
export function ToAccount() {
  return <Navigate to={{ pathname: "/account", search: useLocation().search }} replace />;
}

/** A link back to the app the page was opened from (`?from=<client_id>`), to the page kipitid has registered for it:
 * never a URL the link brings. None for an app kipitid doesn't know or that has no such page. */
function BackToApp() {
  const { t } = useTranslation();
  const from = useSearchParams()[0].get("from");
  const back = useQuery({ queryKey: ["back", from], queryFn: () => api.back(from!), enabled: !!from, staleTime: Infinity });
  if (!back.data) return null;
  return (
    <Button variant="ghost" size="sm" className="-mx-2 -mb-2" asChild>
      <a href={back.data.url}>
        <ArrowLeft data-icon="inline-start" />
        {t("account.backTo", { app: back.data.name })}
      </a>
    </Button>
  );
}

/** Apps hear of an admin only from a sign-in with a second factor, so they can't say this themselves. */
function AdminNoMFA() {
  const { t } = useTranslation();
  if (useQuery(authQuery).data?.adminAccess !== "mfa_setup_required") return null;
  return <p className="rounded-lg border p-3 text-sm">{t("account.adminNoMFA")}</p>;
}

/** What the kipit apps sharing this kipitid show of the person (world): their unit and who sees their profile. */
function Shared() {
  const { t } = useTranslation();
  const me = useMe();
  const world = useQuery(authQuery).data?.world;
  const update = useUpdateMe<User>(useErrorToast()(t("account.saveFailed")));
  if (!world) return null;
  return (
    <>
      <Setting label={t("account.unit")} hint={t("account.unitHint")}>
        <Segmented value={me.unit} onValueChange={(v) => v && update.mutate({ unit: v as User["unit"] })}>
          <SegmentedItem value="kg">kg</SegmentedItem>
          <SegmentedItem value="lb">lb</SegmentedItem>
        </Segmented>
      </Setting>
      <div className="space-y-2">
        <VisibilityPicker legend={t("account.visibility")} of="profile" value={me.visibility} onChange={(visibility) => update.mutate({ visibility })} />
        <p className="text-sm text-muted-foreground">{t("account.visibilityApps")}</p>
      </div>
    </>
  );
}
