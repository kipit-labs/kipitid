import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@kipit-labs/kipitidy/button";
import { CheckboxField } from "@kipit-labs/kipitidy/checkbox-field";
import { CopyField } from "@kipit-labs/kipitidy/copy-button";
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { FloatingTextarea } from "@kipit-labs/kipitidy/floating-textarea";

import { api, type AdminApp, type AppSettings } from "@/lib/api";
import { parseURIs } from "@/lib/apps";
import { errorMessage } from "@/lib/errors";
import { parseDomains } from "@/lib/providers";

/** A secret just made: the only time it shows. A public app has none (""). */
export type AppSecret = { id: string; secret: string };

const fields = (a?: AdminApp) => ({
  id: a?.id ?? "",
  name: a?.name ?? "",
  redirectURIs: a?.redirectURIs.join("\n") ?? "",
  postLogoutRedirectURIs: a?.postLogoutRedirectURIs.join("\n") ?? "",
  groups: a?.groups.join(" ") ?? "",
  skipConsent: a?.skipConsent ?? false,
  mfa: a?.mfa ?? false,
  restricted: a?.restricted ?? false,
  public: false,
});

/** The dialog's form making an app (app unset) or changing one. onSaved gets the secret of an app just made. */
export function AppForm({ app, onSaved }: { app?: AdminApp; onSaved: (made?: AppSecret) => void }) {
  const { t } = useTranslation();
  const [f, setF] = useState(() => fields(app));
  const text = (k: "id" | "name" | "redirectURIs" | "postLogoutRedirectURIs" | "groups") => ({
    value: f[k],
    onChange: (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value }),
  });
  const check = (k: "skipConsent" | "mfa" | "restricted" | "public") => ({ checked: f[k], onCheckedChange: (v: boolean) => setF({ ...f, [k]: v }) });
  const save = useMutation({
    meta: { error: false },
    mutationFn: async (): Promise<AppSecret | undefined> => {
      const set: AppSettings = {
        name: f.name,
        redirectURIs: parseURIs(f.redirectURIs),
        postLogoutRedirectURIs: parseURIs(f.postLogoutRedirectURIs),
        groups: parseDomains(f.groups),
        skipConsent: f.skipConsent,
        mfa: f.mfa,
        restricted: f.restricted,
      };
      if (app) return void (await api.updateClient(app.id, set));
      const made = await api.addClient({ id: f.id.trim(), public: f.public, ...set });
      return { id: made.client.id, secret: made.secret };
    },
    onSuccess: onSaved,
  });
  return (
    <form
      className="contents"
      onSubmit={(e) => {
        e.preventDefault();
        save.mutate();
      }}
    >
      <DialogHeader>
        <DialogTitle>{app ? t("admin.editAppTitle", { name: app.name }) : t("admin.addAppTitle")}</DialogTitle>
        <DialogDescription>{t("admin.appFormDescription")}</DialogDescription>
      </DialogHeader>
      <div className="grid gap-4 md:grid-cols-2">
        {!app && <FloatingInput label={t("admin.clientId")} description={t("admin.appIdHint")} autoFocus required autoComplete="off" {...text("id")} />}
        <FloatingInput label={t("admin.appName")} required autoFocus={!!app} autoComplete="off" {...text("name")} />
        <FloatingTextarea label={t("admin.redirectURIs")} description={t("admin.urisHint")} required className="md:col-span-2" {...text("redirectURIs")} />
        <FloatingTextarea label={t("admin.postLogoutURIs")} description={t("admin.postLogoutHint")} className="md:col-span-2" {...text("postLogoutRedirectURIs")} />
        <FloatingInput label={t("admin.appGroupNames")} description={t("admin.appGroupNamesHint")} autoComplete="off" className="md:col-span-2" {...text("groups")} />
      </div>
      <div className="space-y-3">
        {/* Set once: a secret can't be added or taken away later. */}
        {!app && <CheckboxField label={t("admin.publicApp")} description={t("admin.publicAppHint")} {...check("public")} />}
        <CheckboxField label={t("admin.skipConsent")} description={t("admin.skipConsentHint")} {...check("skipConsent")} />
        <CheckboxField label={t("admin.appMFA")} description={t("admin.appMFAHint")} {...check("mfa")} />
        <CheckboxField label={t("admin.restricted")} description={t("admin.restrictedHint")} {...check("restricted")} />
      </div>
      {save.isError && (
        <p role="alert" className="text-sm text-destructive">
          {errorMessage(save.error)}
        </p>
      )}
      <DialogFooter>
        <Button type="submit" loading={save.isPending}>
          {t(app ? "admin.saveApp" : "admin.addApp")}
        </Button>
      </DialogFooter>
    </form>
  );
}

/** What an app is set up with: its client ID, the secret just made (none for a public app), and the issuer, each to
 * copy. */
export function AppSecretView({ made, onDone }: { made: AppSecret; onDone: () => void }) {
  const { t } = useTranslation();
  const values: [string, string][] = [
    [t("admin.issuer"), window.location.origin],
    [t("admin.clientId"), made.id],
    ...(made.secret ? [[t("admin.clientSecret"), made.secret] as [string, string]] : []),
  ];
  return (
    <>
      <DialogHeader>
        <DialogTitle>{t("admin.appSecretTitle")}</DialogTitle>
        <DialogDescription>{t(made.secret ? "admin.appSecretDescription" : "admin.publicAppDescription")}</DialogDescription>
      </DialogHeader>
      {values.map(([label, value]) => (
        <div key={label} role="group" aria-label={label} className="space-y-1.5">
          <p className="text-sm font-medium">{label}</p>
          <CopyField value={value} label={t("admin.copyValue", { what: label })} />
        </div>
      ))}
      <DialogFooter>
        <Button onClick={onDone}>{t("admin.appSecretSaved")}</Button>
      </DialogFooter>
    </>
  );
}
