import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound, Plus } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Badge } from "@kipit-labs/kipitidy/badge";
import { Button } from "@kipit-labs/kipitidy/button";
import { ConfirmDialog } from "@kipit-labs/kipitidy/confirm-dialog";
import { ChoiceTile } from "@kipit-labs/kipitidy/choice-tile";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";
import { EmptyState } from "@kipit-labs/kipitidy/empty-state";
import { PageHeader } from "@kipit-labs/kipitidy/page-header";
import { Section } from "@kipit-labs/kipitidy/section";
import { Switch } from "@kipit-labs/kipitidy/switch";

import { api, type ExternalProvider } from "@/lib/api";

import { ListState } from "@/features/layout/ListState";
import { ProviderForm } from "./ProviderForm";
import { presetFor, type ProviderPreset, providerPresets } from "./providerPresets";

const providersKey = ["admin", "providers"];

/** The OpenID Connect providers people sign in to kipitid with, kipitid being their client. */
export function AdminProviders() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  // Picking a preset, then filling its form.
  const [adding, setAdding] = useState<ProviderPreset | "pick">();
  const providers = useQuery({ queryKey: providersKey, queryFn: api.providers });
  // The sign-in page lists them too.
  const changed = () => Promise.all([qc.invalidateQueries({ queryKey: providersKey }), qc.invalidateQueries({ queryKey: ["auth"] })]);
  // Off, for a provider that can't be trusted for now: no one signs in through it, and its links stay.
  const signIn = useMutation({
    meta: { error: t("admin.saveFailed") },
    mutationFn: ({ p, on }: { p: ExternalProvider; on: boolean }) => api.setProviderSignIn(p.id, on),
    onSettled: () => void changed(),
  });
  const remove = useMutation({
    meta: { error: t("admin.saveFailed") },
    mutationFn: (p: ExternalProvider) => api.removeProvider(p.id),
    onSuccess: (_, p) => {
      toast.success(t("admin.providerRemoved", { name: p.name }));
      void changed();
    },
  });
  const addButton = (
    <Button onClick={() => setAdding("pick")}>
      <Plus data-icon="inline-start" />
      {t("admin.addProviderOpen")}
    </Button>
  );
  return (
    <div className="space-y-6">
      <PageHeader title={t("admin.providerList")} description={t("admin.providersDescription")} actions={providers.data?.length ? addButton : undefined} />
      {providers.data?.length === 0 ? (
        <EmptyState icon={KeyRound} title={t("admin.noProviders")} description={t("admin.noProvidersHint")} action={addButton} />
      ) : (
        <Section>
          <ListState query={providers} rows={2} />
          {providers.data && (
            <ul aria-label={t("admin.providerList")} className="divide-y">
              {providers.data.map((p) => (
                <li key={p.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3 first:pt-0 last:pb-0">
                  <span aria-hidden className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-muted [&>svg]:size-5">
                    {presetFor(p.issuer).icon}
                  </span>
                  <div className="min-w-0 flex-1 basis-48">
                    <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
                      {p.name}
                      <Badge variant="outline">
                        {p.policy === "link"
                          ? t("admin.policyLink")
                          : p.domains?.length
                            ? t("admin.createsFor", { domains: p.domains.join(", ") })
                            : t("admin.policyCreate")}
                      </Badge>
                    </p>
                    <p className="truncate text-xs text-muted-foreground">{p.issuer}</p>
                  </div>
                  <label className="flex items-center gap-2 text-sm">
                    <Switch
                      aria-label={t("admin.signInThrough", { name: p.name })}
                      checked={!p.signInOff}
                      disabled={signIn.isPending}
                      onCheckedChange={(on) => signIn.mutate({ p, on })}
                    />
                    <span className={p.signInOff ? "text-destructive" : "text-muted-foreground"}>{t(p.signInOff ? "admin.signInOff" : "admin.signInOn")}</span>
                  </label>
                  <ConfirmDialog
                    trigger={
                      <Button size="sm" variant="destructive" aria-label={t("admin.removeProviderOf", { name: p.name })}>
                        {t("admin.removeProvider")}
                      </Button>
                    }
                    title={t("admin.removeProviderTitle", { name: p.name })}
                    description={t("admin.removeProviderDescription")}
                    confirmLabel={t("admin.removeProvider")}
                    cancelLabel={t("common.cancel")}
                    onConfirm={() => remove.mutate(p)}
                  />
                </li>
              ))}
            </ul>
          )}
        </Section>
      )}
      <Dialog open={!!adding} onOpenChange={(open) => !open && setAdding(undefined)}>
        <DialogContent className="sm:max-w-2xl">
          {adding === "pick" && (
            <>
              <DialogHeader>
                <DialogTitle>{t("admin.providerTitle")}</DialogTitle>
                <DialogDescription>{t("admin.providerPick")}</DialogDescription>
              </DialogHeader>
              <div className="grid gap-3 sm:grid-cols-2">
                {providerPresets.map((p) => (
                  <ChoiceTile
                    key={p.id}
                    icon={p.icon}
                    title={t(`admin.providerPreset.${p.id}.label`)}
                    description={t(`admin.providerPreset.${p.id}.description`)}
                    onClick={() => setAdding(p)}
                  />
                ))}
              </div>
            </>
          )}
          {/* Unmounts when closed: the secret doesn't stay. */}
          {adding && adding !== "pick" && (
            <ProviderForm
              key={adding.id}
              preset={adding}
              onBack={() => setAdding("pick")}
              onAdded={() => {
                setAdding(undefined);
                void changed();
              }}
            />
          )}
        </DialogContent>
      </Dialog>
    </div>
  );
}
