import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useContext, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { PageHeader } from "@kipit-labs/kipitidy/page-header";
import { SettingRow, SettingsGroup } from "@kipit-labs/kipitidy/settings-group";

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
    <div className="mx-auto w-full max-w-3xl space-y-8">
      <PageHeader title={t("admin.branding")} description={t("admin.brandingDescription")} />
      <form
        className="space-y-8"
        onSubmit={(e) => {
          e.preventDefault();
          if (coloursOK(form)) save.mutate({ ...theme, name: name.trim() });
        }}
      >
        <SettingsGroup title={t("admin.nameAndLogo")}>
          <FloatingInput label={t("admin.brandName")} description={t("admin.brandNameHint")} maxLength={40} value={name} onChange={(e) => setName(e.target.value)} />
          <Logo />
        </SettingsGroup>
        <SettingsGroup title={t("admin.themePresets")} description={t("admin.themePresetsHint")}>
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
            {presets.map((p) => (
              <PresetTile key={p.id} {...p} selected={sameTheme(theme, p.theme)} onClick={() => setForm(formTheme(p.theme))} />
            ))}
          </div>
        </SettingsGroup>
        <SettingsGroup title={t("admin.colours")}>
          <Colours form={form} set={set} />
        </SettingsGroup>
        <SettingsGroup title={t("admin.shapeAndType")}>
          <ShapeAndType form={form} set={set} />
        </SettingsGroup>
        {dirty && (
          <div className="sticky bottom-[calc(var(--tab-bar-height,0px)+1rem)] z-20 flex flex-wrap items-center gap-2 rounded-xl border bg-popover py-2 pr-2 pl-4 text-sm shadow-lg">
            {save.isError ? (
              <p role="alert" className="min-w-0 flex-1 basis-48 text-destructive">
                {errorMessage(save.error)}
              </p>
            ) : (
              <p className="flex-auto">{t("admin.unsaved")}</p>
            )}
            <Button
              type="button"
              size="sm"
              variant="ghost"
              onClick={() => {
                setForm(formTheme(saved));
                setName(saved.name ?? "");
              }}
            >
              {t("admin.brandingDiscard")}
            </Button>
            <Button type="submit" size="sm" loading={save.isPending} disabled={!coloursOK(form)}>
              {t("admin.brandingSave")}
            </Button>
          </div>
        )}
      </form>
    </div>
  );
}

/** The instance's logo: a PNG or JPEG, which the server shrinks and re-encodes. Saved as it is picked. */
function Logo() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const input = useRef<HTMLInputElement>(null);
  const branding = useQuery(authQuery).data?.branding ?? {};
  const saved = (b: Branding) => {
    qc.setQueryData(authQuery.queryKey, (old?: AuthState) => old && { ...old, branding: b });
    toast.success(t("admin.brandingSaved"));
  };
  const upload = useMutation({ meta: { error: false }, mutationFn: api.setLogo, onSuccess: saved });
  const remove = useMutation({ meta: { error: t("admin.saveFailed") }, mutationFn: api.removeLogo, onSuccess: saved });
  return (
    <SettingRow
      label={t("admin.logo")}
      value={<img src={logoURL(branding)} alt={t("admin.logoPreview")} className="mb-1.5 size-14 rounded-md border object-contain p-1" />}
      hint={
        upload.isError ? (
          <span role="alert" className="text-destructive">
            {errorMessage(upload.error)}
          </span>
        ) : (
          t("admin.logoDescription")
        )
      }
    >
      <div className="flex flex-wrap justify-end gap-2">
        <input
          ref={input}
          type="file"
          accept="image/png,image/jpeg"
          aria-label={t("admin.logoFile")}
          className="hidden"
          onChange={(e) => {
            const file = e.target.files?.[0];
            if (file) upload.mutate(file);
            e.target.value = "";
          }}
        />
        {branding.logo && (
          <Button type="button" size="sm" variant="outline" aria-label={t("admin.logoRemove")} loading={remove.isPending} onClick={() => remove.mutate()}>
            {t("account.pictureRemove")}
          </Button>
        )}
        <Button type="button" size="sm" variant="outline" loading={upload.isPending} onClick={() => input.current?.click()}>
          {t(branding.logo ? "account.pictureChange" : "account.pictureAdd")}
        </Button>
      </div>
    </SettingRow>
  );
}
