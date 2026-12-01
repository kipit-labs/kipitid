import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useContext, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { PageHeader } from "@kipit-labs/kipitidy/page-header";
import { Section } from "@kipit-labs/kipitidy/section";

import { api, type AuthState, type Branding, type Theme } from "@/lib/api";
import { authQuery } from "@/lib/auth";
import { logoURL } from "@/lib/branding";
import { errorMessage } from "@/lib/errors";
import { coloursOK, formTheme, type FormTheme, presets, sameTheme, themeOf } from "@/lib/theme";

import { BrandingPreview } from "@/lib/branding";
import { Colours, PresetTile, ShapeAndType } from "./BrandingTheme";

/** The instance's name and theme. The whole UI shows the theme while it's edited; the server checks each accent is
 * readable in its theme. */
export function AdminBranding() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const saved = useQuery(authQuery).data?.branding ?? {};
  const setPreview = useContext(BrandingPreview);
  const [name, setName] = useState(saved.name ?? "");
  const [form, setForm] = useState<FormTheme>(() => formTheme(saved));
  const theme = themeOf(form);
  const dirty = name.trim() !== (saved.name ?? "") || !sameTheme(theme, saved);
  const previewKey = JSON.stringify(theme);
  useEffect(() => setPreview(dirty ? (JSON.parse(previewKey) as Theme) : null), [dirty, previewKey, setPreview]);
  useEffect(() => () => setPreview(null), [setPreview]);
  const set = (k: keyof FormTheme, v: string) => setForm((f) => ({ ...f, [k]: v }));
  const save = useMutation({
    meta: { error: false },
    mutationFn: api.setBranding,
    onSuccess: (branding) => {
      qc.setQueryData(authQuery.queryKey, (old?: AuthState) => old && { ...old, branding });
      setForm(formTheme(branding));
      setName(branding.name ?? "");
      toast.success(t("admin.brandingSaved"));
    },
  });
  return (
    <div className="max-w-4xl space-y-6">
      <PageHeader title={t("admin.branding")} description={t("admin.brandingDescription")} />
      <form
        className="space-y-6"
        onSubmit={(e) => {
          e.preventDefault();
          if (coloursOK(form)) save.mutate({ ...theme, name: name.trim() });
        }}
      >
        <Section title={t("admin.themePresets")} description={t("admin.themePresetsHint")}>
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
            {presets.map((p) => (
              <PresetTile key={p.id} {...p} selected={sameTheme(theme, p.theme)} onClick={() => setForm(formTheme(p.theme))} />
            ))}
          </div>
        </Section>
        <Section title={t("admin.brandName")}>
          <FloatingInput label={t("admin.brandName")} description={t("admin.brandNameHint")} maxLength={40} value={name} onChange={(e) => setName(e.target.value)} />
        </Section>
        <Section title={t("admin.colours")}>
          <Colours form={form} set={set} />
        </Section>
        <Section title={t("admin.shapeAndType")}>
          <ShapeAndType form={form} set={set} />
        </Section>
        {save.isError && (
          <p role="alert" className="text-sm text-destructive">
            {errorMessage(save.error)}
          </p>
        )}
        <div className="flex flex-wrap gap-2">
          <Button type="submit" loading={save.isPending} disabled={!coloursOK(form)}>
            {t("admin.brandingSave")}
          </Button>
          {dirty && (
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                setForm(formTheme(saved));
                setName(saved.name ?? "");
              }}
            >
              {t("admin.brandingDiscard")}
            </Button>
          )}
        </div>
      </form>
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
