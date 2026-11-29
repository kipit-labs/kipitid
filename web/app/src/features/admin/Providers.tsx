import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { ConfirmDialog } from "@kipit-labs/kipitidy/confirm-dialog";
import { CopyField } from "@kipit-labs/kipitidy/copy-button";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { Loading } from "@kipit-labs/kipitidy/loading";
import { Section } from "@kipit-labs/kipitidy/section";
import { Segmented, SegmentedItem } from "@kipit-labs/kipitidy/segmented";
import { Switch } from "@kipit-labs/kipitidy/switch";

import { api, type ExternalPolicy, type ExternalProvider } from "@/lib/api";
import { errorMessage } from "@/lib/errors";
import { parseDomains } from "@/lib/providers";

const providersKey = ["admin", "providers"];

/** Where providers send people back: what the admin registers kipitid's client with, at the provider. */
const redirectURI = () => `${window.location.origin}/api/auth/external/callback`;

const empty = { name: "", issuer: "", clientId: "", clientSecret: "", policy: "link" as ExternalPolicy, domains: "" };

/** The OpenID Connect providers people sign in to kipitid with, kipitid being their client. */
export function AdminProviders() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [f, setF] = useState(empty);
  const set = (k: keyof typeof f) => (v: string) => setF({ ...f, [k]: v });
  const providers = useQuery({ queryKey: providersKey, queryFn: api.providers });
  // The sign-in page lists them too.
  const changed = () => Promise.all([qc.invalidateQueries({ queryKey: providersKey }), qc.invalidateQueries({ queryKey: ["auth"] })]);
  const add = useMutation({
    meta: { error: false },
    mutationFn: () => api.addProvider({ ...f, domains: f.policy === "create" ? parseDomains(f.domains) : [] }),
    // The list shows it: no toast to cover it on a phone.
    onSuccess: () => {
      setF(empty);
      void changed();
    },
  });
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
  return (
    <div className="space-y-4">
      <Section title={t("admin.providerTitle")} description={t("admin.providerDescription")}>
        <div className="space-y-1.5">
          <p className="text-sm font-medium">{t("admin.redirectURI")}</p>
          <CopyField label={t("admin.copyRedirectURI")} value={redirectURI()} />
        </div>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            add.mutate();
          }}
        >
          <FloatingInput label={t("admin.providerName")} required autoComplete="off" value={f.name} onChange={(e) => set("name")(e.target.value)} />
          <FloatingInput label={t("admin.issuer")} type="url" required autoComplete="off" value={f.issuer} onChange={(e) => set("issuer")(e.target.value)} />
          <FloatingInput label={t("admin.clientId")} required autoComplete="off" value={f.clientId} onChange={(e) => set("clientId")(e.target.value)} />
          <FloatingInput
            label={t("admin.clientSecret")}
            type="password"
            required
            autoComplete="off"
            value={f.clientSecret}
            onChange={(e) => set("clientSecret")(e.target.value)}
          />
          <div role="group" aria-label={t("admin.policy")} className="space-y-2">
            <p className="text-sm font-medium">{t("admin.policy")}</p>
            <Segmented value={f.policy} onValueChange={set("policy")}>
              <SegmentedItem value="link">{t("admin.policyLink")}</SegmentedItem>
              <SegmentedItem value="create">{t("admin.policyCreate")}</SegmentedItem>
            </Segmented>
            <p className="text-xs text-muted-foreground">{t(f.policy === "create" ? "admin.policyCreateHint" : "admin.policyLinkHint")}</p>
          </div>
          {f.policy === "create" && (
            <FloatingInput
              label={t("admin.domains")}
              description={t("admin.domainsHint")}
              autoComplete="off"
              value={f.domains}
              onChange={(e) => set("domains")(e.target.value)}
            />
          )}
          {add.isError && (
            <p role="alert" className="text-sm text-destructive">
              {errorMessage(add.error)}
            </p>
          )}
          <Button type="submit" loading={add.isPending}>
            {t("admin.addProvider")}
          </Button>
        </form>
      </Section>
      <Section title={t("admin.providerList")}>
        {providers.isPending ? (
          <Loading className="py-4" />
        ) : providers.data?.length ? (
          <ul aria-label={t("admin.providerList")} className="divide-y">
            {providers.data.map((p) => (
              <li key={p.id} className="flex items-center gap-2 py-2 first:pt-0 last:pb-0">
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-medium">{p.name}</p>
                  <p className="truncate text-xs text-muted-foreground">{p.issuer}</p>
                  {p.signInOff && <p className="text-xs font-medium text-destructive">{t("admin.signInOff")}</p>}
                  <p className="text-xs text-muted-foreground">
                    {p.policy === "link"
                      ? t("admin.policyLink")
                      : p.domains?.length
                        ? t("admin.createsFor", { domains: p.domains.join(", ") })
                        : t("admin.policyCreate")}
                  </p>
                </div>
                <Switch
                  aria-label={t("admin.signInThrough", { name: p.name })}
                  checked={!p.signInOff}
                  disabled={signIn.isPending}
                  onCheckedChange={(on) => signIn.mutate({ p, on })}
                />
                <ConfirmDialog
                  trigger={
                    <Button size="sm" variant="ghost" aria-label={t("admin.removeProviderOf", { name: p.name })}>
                      {t("admin.removeProvider")}
                    </Button>
                  }
                  title={t("admin.removeProviderTitle", { name: p.name })}
                  description={t("admin.removeProviderDescription")}
                  confirmLabel={t("admin.removeProvider")}
                  cancelLabel={t("common.cancel")}
                  destructive
                  onConfirm={() => remove.mutate(p)}
                />
              </li>
            ))}
          </ul>
        ) : (
          <p className="text-sm text-muted-foreground">{t("admin.noProviders")}</p>
        )}
      </Section>
    </div>
  );
}
