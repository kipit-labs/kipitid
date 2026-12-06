import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { AdminGate, Shell, Switch } from "@kipit-labs/accounts";
import { Button } from "@kipit-labs/kipitidy/button";
import { CardContent } from "@kipit-labs/kipitidy/card";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { Loading } from "@kipit-labs/kipitidy/loading";

import { api, isAdmin, type ConnectRequest } from "@/lib/api";
import { useMe } from "@/lib/auth";
import { errorMessage } from "@/lib/errors";

/** Where a kipit app sends its admin to connect it: an admin of this kipitid sees who asks, where its codes go and
 * what it gets, and connects it or not; either way the browser goes back to the app. Admin pages' second factor
 * first. */
export function Connect() {
  const { t } = useTranslation();
  if (!isAdmin(useMe()))
    return (
      <Shell title={t("connect.invalidTitle")} footer={<Switch to="/" link={t("connect.backToAccount")} />}>
        <CardContent>
          <p role="alert" className="text-sm">
            {t("connect.adminOnly")}
          </p>
        </CardContent>
      </Shell>
    );
  return (
    <AdminGate>
      <ConnectScreen />
    </AdminGate>
  );
}

function ConnectScreen() {
  const { t } = useTranslation();
  const search = window.location.search;
  const preview = useQuery({ queryKey: ["connect", search], queryFn: () => api.previewConnect(search), retry: false, staleTime: Infinity });
  const [clientId, setClientId] = useState<string>();
  const answer = useMutation({
    meta: { error: false },
    mutationFn: (deny: boolean) => {
      const q = new URLSearchParams(search);
      const req: ConnectRequest = {
        appUrl: q.get("app_url") ?? "",
        name: q.get("name") ?? "",
        kind: q.get("kind") ?? "",
        state: q.get("state") ?? "",
        codeChallenge: q.get("code_challenge") ?? "",
        clientId: clientId ?? preview.data?.clientId ?? "",
      };
      return api.approveConnect({ ...req, deny });
    },
    onSuccess: ({ redirect }) => window.location.assign(redirect),
  });
  if (preview.isPending) return <Loading className="min-h-svh items-center" />;
  if (preview.isError)
    return (
      <Shell title={t("connect.invalidTitle")} footer={<Switch to="/" link={t("connect.backToAccount")} />}>
        <CardContent>
          <p role="alert" className="text-sm text-muted-foreground">
            {errorMessage(preview.error)}
          </p>
        </CardContent>
      </Shell>
    );
  const p = preview.data;
  return (
    <Shell title={t("connect.title", { name: p.name })} subtitle={t("connect.subtitle", { host: p.host })}>
      <CardContent>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            answer.mutate(false);
          }}
        >
          <ul aria-label={t("connect.gets", { name: p.name })} className="list-disc space-y-1 pl-5 text-sm">
            <li>{t("connect.signIn")}</li>
            <li>{t("connect.people")}</li>
          </ul>
          <FloatingInput
            label={t("connect.clientId")}
            description={t("connect.clientIdHint")}
            required
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            value={clientId ?? p.clientId}
            onChange={(e) => setClientId(e.target.value)}
          />
          <details className="text-sm">
            <summary className="cursor-pointer text-muted-foreground">{t("connect.urls")}</summary>
            <ul className="mt-2 space-y-1 font-mono text-xs break-all">
              {[...p.redirectURIs, ...p.postLogoutRedirectURIs, p.poke].map((u) => (
                <li key={u}>{u}</li>
              ))}
            </ul>
          </details>
          {answer.error != null && (
            <p role="alert" className="text-sm text-destructive">
              {errorMessage(answer.error)}
            </p>
          )}
          <Button type="submit" size="lg" className="h-11 w-full rounded-xl" loading={answer.isPending && !answer.variables}>
            {t("connect.approve")}
          </Button>
          <Button
            type="button"
            size="lg"
            variant="outline"
            className="h-11 w-full rounded-xl"
            loading={answer.isPending && answer.variables}
            onClick={() => answer.mutate(true)}
          >
            {t("connect.deny")}
          </Button>
        </form>
      </CardContent>
    </Shell>
  );
}
