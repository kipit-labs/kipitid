import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { PageHeader } from "@kipit-labs/kipitidy/page-header";
import { Section } from "@kipit-labs/kipitidy/section";

import { api, type AuthState, type Branding } from "@/lib/api";
import { authQuery } from "@/lib/auth";
import { logoURL } from "@/lib/branding";
import { errorMessage } from "@/lib/errors";

/** The instance's name and accents. The server checks each accent is readable in its theme. */
export function AdminBranding() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const saved = useQuery(authQuery).data?.branding ?? {};
  const [b, setB] = useState<Branding>({ name: saved.name ?? "", accent: saved.accent ?? "", accentDark: saved.accentDark ?? "" });
  const set = (k: keyof Branding) => (e: React.ChangeEvent<HTMLInputElement>) => setB({ ...b, [k]: e.target.value });
  const save = useMutation({
    meta: { error: false },
    mutationFn: api.setBranding,
    onSuccess: (branding) => {
      qc.setQueryData(authQuery.queryKey, (old?: AuthState) => old && { ...old, branding });
      toast.success(t("admin.brandingSaved"));
    },
  });
  const accent = (k: "accent" | "accentDark", hint: string) => (
    <div className="flex items-start gap-3">
      <FloatingInput className="flex-1" label={t(`admin.${k}`)} description={hint} autoCapitalize="none" spellCheck={false} value={b[k]} onChange={set(k)} />
      <span aria-hidden className="mt-2 size-9 shrink-0 rounded-md border" style={{ background: /^#[0-9a-fA-F]{6}$/.test(b[k] ?? "") ? b[k] : undefined }} />
    </div>
  );
  return (
    <div className="max-w-2xl space-y-6">
      <PageHeader title={t("admin.branding")} description={t("admin.brandingDescription")} />
      <Section>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            save.mutate(b);
          }}
        >
          <FloatingInput label={t("admin.brandName")} description={t("admin.brandNameHint")} maxLength={40} value={b.name} onChange={set("name")} />
          {accent("accent", t("admin.accentHint"))}
          {accent("accentDark", t("admin.accentDarkHint"))}
          {save.isError && (
            <p role="alert" className="text-sm text-destructive">
              {errorMessage(save.error)}
            </p>
          )}
          <Button type="submit" loading={save.isPending}>
            {t("admin.brandingSave")}
          </Button>
        </form>
      </Section>
      <Logo />
    </div>
  );
}

/** The instance's logo: a PNG or JPEG, which the server shrinks and re-encodes. */
function Logo() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const branding = useQuery(authQuery).data?.branding ?? {};
  const saved = (b: Branding) => {
    qc.setQueryData(authQuery.queryKey, (old?: AuthState) => old && { ...old, branding: b });
    toast.success(t("admin.brandingSaved"));
  };
  const upload = useMutation({ meta: { error: false }, mutationFn: api.setLogo, onSuccess: saved });
  const remove = useMutation({ meta: { error: t("admin.saveFailed") }, mutationFn: api.removeLogo, onSuccess: saved });
  return (
    <Section title={t("admin.logo")} description={t("admin.logoDescription")}>
      <div className="flex flex-wrap items-center gap-4">
        <img src={logoURL(branding)} alt={t("admin.logoPreview")} className="size-16 rounded-md border object-contain p-1" />
        <label className="text-sm">
          <span className="mb-1 block font-medium">{t("admin.logoFile")}</span>
          <input
            type="file"
            accept="image/png,image/jpeg"
            className="block max-w-full text-sm"
            disabled={upload.isPending}
            onChange={(e) => {
              const file = e.target.files?.[0];
              if (file) upload.mutate(file);
              e.target.value = "";
            }}
          />
        </label>
        {branding.logo && (
          <Button variant="outline" loading={remove.isPending} onClick={() => remove.mutate()}>
            {t("admin.logoRemove")}
          </Button>
        )}
      </div>
      {upload.isError && (
        <p role="alert" className="mt-2 text-sm text-destructive">
          {errorMessage(upload.error)}
        </p>
      )}
    </Section>
  );
}
