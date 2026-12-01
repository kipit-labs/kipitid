import { useMutation } from "@tanstack/react-query";
import { ChevronLeft } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@kipit-labs/kipitidy/button";
import { CopyButton } from "@kipit-labs/kipitidy/copy-button";
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { HowTo } from "@kipit-labs/kipitidy/how-to";
import { Segmented, SegmentedItem } from "@kipit-labs/kipitidy/segmented";

import { api, type ExternalPolicy } from "@/lib/api";
import { errorMessage } from "@/lib/errors";
import { parseDomains } from "@/lib/providers";

import { guide, type ProviderPreset } from "./providerPresets";

/** Where providers send people back: what the admin registers kipitid's client with, at the provider. */
const redirectURI = () => `${window.location.origin}/api/auth/external/callback`;

/** The dialog's form adding a provider, with the redirect URI to register at it first and the preset's guide to
 * doing so. onAdded once it is. */
export function ProviderForm({ preset: p, onBack, onAdded }: { preset: ProviderPreset; onBack: () => void; onAdded: () => void }) {
  const { t } = useTranslation();
  const [f, setF] = useState({ name: p.name, issuer: p.issuer ?? "", clientId: "", clientSecret: "", policy: "link" as ExternalPolicy, domains: "" });
  const label = t(`admin.providerPreset.${p.id}.label`);
  const set = (k: keyof typeof f) => (v: string) => setF({ ...f, [k]: v });
  const add = useMutation({
    meta: { error: false },
    mutationFn: () => api.addProvider({ ...f, domains: f.policy === "create" ? parseDomains(f.domains) : [] }),
    onSuccess: onAdded,
  });
  const uri = redirectURI();
  return (
    <form
      className="contents"
      onSubmit={(e) => {
        e.preventDefault();
        add.mutate();
      }}
    >
      <DialogHeader>
        <DialogTitle className="flex items-center gap-2 [&>svg]:size-5">
          {p.icon}
          {p.id === "other" ? t("admin.providerTitle") : t("admin.providerConnect", { name: label })}
        </DialogTitle>
        <DialogDescription>{t("admin.providerDescription")}</DialogDescription>
      </DialogHeader>
      <HowTo label={t("admin.providerGuide", { name: p.id === "other" ? t("admin.providerPreset.other.provider") : label })} steps={guide(p, t, uri)} />
      <div className="space-y-1.5">
        <p className="text-sm font-medium">{t("admin.redirectURI")}</p>
        <div className="flex items-center gap-1 rounded-lg border bg-muted/40 py-1 pr-1 pl-2.5">
          {/* Breaks after a slash, never inside a word. */}
          <code className="flex-1 font-mono text-xs break-normal">
            {uri.split("/").map((part, i) => (
              <span key={i}>
                {i > 0 && "/"}
                <wbr />
                {part}
              </span>
            ))}
          </code>
          <CopyButton value={uri} label={t("admin.copyRedirectURI")} />
        </div>
      </div>
      <div className="grid gap-4 md:grid-cols-2">
        <FloatingInput label={t("admin.providerName")} autoFocus required autoComplete="off" value={f.name} onChange={(e) => set("name")(e.target.value)} />
        {!p.issuer && (
          <FloatingInput
            label={t("admin.issuer")}
            type="url"
            required
            autoComplete="off"
            placeholder={p.issuerPlaceholder}
            value={f.issuer}
            onChange={(e) => set("issuer")(e.target.value)}
          />
        )}
        <FloatingInput label={t("admin.clientId")} required autoComplete="off" value={f.clientId} onChange={(e) => set("clientId")(e.target.value)} />
        <FloatingInput
          label={t("admin.clientSecret")}
          type="password"
          required
          autoComplete="off"
          value={f.clientSecret}
          onChange={(e) => set("clientSecret")(e.target.value)}
        />
        <div role="group" aria-label={t("admin.policy")} className="space-y-2 md:col-span-2">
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
            className="md:col-span-2"
            value={f.domains}
            onChange={(e) => set("domains")(e.target.value)}
          />
        )}
      </div>
      {add.isError && (
        <p role="alert" className="text-sm text-destructive">
          {errorMessage(add.error)}
        </p>
      )}
      <DialogFooter>
        <Button type="button" variant="ghost" disabled={add.isPending} onClick={onBack}>
          <ChevronLeft data-icon="inline-start" />
          {t("admin.providerBack")}
        </Button>
        <Button type="submit" loading={add.isPending}>
          {t("admin.addProvider")}
        </Button>
      </DialogFooter>
    </form>
  );
}
