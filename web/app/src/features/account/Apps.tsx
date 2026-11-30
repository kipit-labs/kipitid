import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { Section } from "@kipit-labs/kipitidy/section";

import { api, type GrantedApp } from "@/lib/api";
import { formatDateTime } from "@/lib/format";

const appsKey = ["apps"];

/** The apps the person allowed to sign them in, each revocable: its next sign-in asks again. None, no section. */
export function Apps() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const apps = useQuery({ queryKey: appsKey, queryFn: api.apps });
  const revoke = useMutation({
    meta: { error: t("apps.revokeFailed") },
    mutationFn: (a: GrantedApp) => api.revokeApp(a.id),
    onSuccess: (_, a) => {
      toast.success(t("apps.revoked", { app: a.name }));
      void qc.invalidateQueries({ queryKey: appsKey });
    },
  });
  if (!apps.data?.length) return null;
  return (
    <Section title={t("apps.title")} description={t("apps.description")}>
      <ul aria-label={t("apps.title")} className="divide-y">
        {apps.data.map((a) => (
          <li key={a.id} className="flex items-center gap-3 py-2 first:pt-0 last:pb-0">
            <div className="min-w-0 flex-1">
              <p className="truncate text-sm font-medium">{a.name}</p>
              <p className="text-xs text-muted-foreground">
                {[t("apps.since", { date: formatDateTime(a.grantedAt) }), a.skipsConsent && t("apps.skipsConsent")].filter(Boolean).join(" · ")}
              </p>
            </div>
            <Button variant="ghost" size="sm" aria-label={t("apps.revokeOne", { app: a.name })} disabled={revoke.isPending} onClick={() => revoke.mutate(a)}>
              {t("apps.revoke")}
            </Button>
          </li>
        ))}
      </ul>
    </Section>
  );
}
