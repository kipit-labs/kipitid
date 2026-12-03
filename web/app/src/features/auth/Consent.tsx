import { useMutation, useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Shell, Switch } from "@kipit-labs/accounts";
import { Button } from "@kipit-labs/kipitidy/button";
import { CardContent } from "@kipit-labs/kipitidy/card";
import { Loading } from "@kipit-labs/kipitidy/loading";

import { pendingAuthRequest } from "@/lib/auth";
import { errorMessage } from "@/lib/errors";
import { oidc, screenQuery } from "@/lib/oidc";

/** The scopes a consent screen names, in the order it lists them; openid says nothing a person needs to read. */
const shown = ["profile", "email", "groups", "offline_access"];

/** Where kipitid sends an app's sign-in the person hasn't allowed yet: the app, where its code goes, what it would
 * know. Allowing or not goes back through kipitid, to the app. */
export function Consent() {
  const { t } = useTranslation();
  const id = pendingAuthRequest() ?? "";
  const screen = useQuery(screenQuery(id));
  const answer = useMutation({
    meta: { error: false },
    mutationFn: (deny: boolean) =>
      oidc<{ redirect: string }>("consent", { method: "POST", body: new URLSearchParams({ id, ...(deny && { deny: "1" }) }) }),
    onSuccess: ({ redirect }) => window.location.assign(redirect),
  });
  if (screen.isPending) return <Loading className="min-h-svh items-center" />;
  if (screen.isError)
    return (
      <Shell title={t("consent.goneTitle")}>
        <CardContent>
          <p role="alert" className="text-sm text-muted-foreground">
            {t("consent.gone")}
          </p>
        </CardContent>
      </Shell>
    );
  const { app, host, scopes } = screen.data;
  return (
    <Shell title={t("consent.title", { app })} subtitle={t("consent.subtitle", { host })}>
      <CardContent className="space-y-4">
        <ul aria-label={t("consent.scopes", { app })} className="list-disc space-y-1 pl-5 text-sm">
          <li>{t("consent.scope.openid")}</li>
          {shown
            .filter((s) => scopes.includes(s))
            .map((s) => (
              <li key={s}>{t(`consent.scope.${s}`)}</li>
            ))}
        </ul>
        {answer.error != null && (
          <p role="alert" className="text-sm text-destructive">
            {errorMessage(answer.error)}
          </p>
        )}
        <Button size="lg" className="h-11 w-full rounded-xl" loading={answer.isPending && !answer.variables} onClick={() => answer.mutate(false)}>
          {t("consent.allow")}
        </Button>
        <Button size="lg" variant="outline" className="h-11 w-full rounded-xl" loading={answer.isPending && answer.variables} onClick={() => answer.mutate(true)}>
          {t("consent.deny")}
        </Button>
      </CardContent>
    </Shell>
  );
}

/** Where kipitid sends a restricted app's sign-in for someone in none of its groups: it says why, and the app only
 * hears nothing back. */
export function NoAccess() {
  const { t } = useTranslation();
  const id = pendingAuthRequest() ?? "";
  const screen = useQuery(screenQuery(id));
  if (screen.isPending) return <Loading className="min-h-svh items-center" />;
  const app = screen.data?.app;
  return (
    <Shell title={app ? t("consent.noAccessTitle", { app }) : t("consent.noAccessAnyTitle")} footer={<Switch to="/" link={t("consent.backToAccount")} />}>
      <CardContent>
        <p role="alert" className="text-sm">
          {t("errors.app_restricted")}
        </p>
      </CardContent>
    </Shell>
  );
}
