import { useMutation, useQuery } from "@tanstack/react-query";
import { ChevronDown } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@kipit-labs/kipitidy/button";
import { CheckboxField } from "@kipit-labs/kipitidy/checkbox-field";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@kipit-labs/kipitidy/collapsible";
import { CopyField } from "@kipit-labs/kipitidy/copy-button";
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { ListInput } from "@kipit-labs/kipitidy/list-input";

import { api, type AdminApp, type AppSettings } from "@/lib/api";
import { filled } from "@/lib/apps";
import { errorMessage } from "@/lib/errors";

import { sharedGroupsKey } from "./Groups";

/** A secret just made: the only time it shows. A public app has none (""). */
export type AppSecret = { id: string; secret: string };

const fields = (a?: AdminApp) => ({
  id: a?.id ?? "",
  name: a?.name ?? "",
  url: a?.url ?? "",
  redirectURIs: a?.redirectURIs ?? [],
  postLogoutRedirectURIs: a?.postLogoutRedirectURIs ?? [],
  groups: a?.groups ?? [],
  skipConsent: a?.skipConsent ?? false,
  mfa: a?.mfa ?? false,
  restricted: a?.restricted ?? false,
  allowedGroups: a?.allowedGroups ?? [],
  public: false,
  poke: a?.poke ?? "",
});

/** The dialog's form making an app (app unset) or changing one. onSaved gets the secret of an app just made. */
export function AppForm({ app, onSaved }: { app?: AdminApp; onSaved: (made?: AppSecret) => void }) {
  const { t } = useTranslation();
  const [f, setF] = useState(() => fields(app));
  const text = (k: "id" | "name" | "url" | "poke") => ({ value: f[k], onChange: (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value }) });
  const list = (k: "redirectURIs" | "postLogoutRedirectURIs" | "groups") => ({
    values: f[k],
    onChange: (v: string[]) => setF({ ...f, [k]: v }),
    removeLabel: (v: string) => t("admin.removeValue", { value: v }),
    autoCapitalize: "none",
    autoComplete: "off",
    spellCheck: false,
  });
  // Open from the start when the app already uses one of its settings.
  const [advanced, setAdvanced] = useState(!!(app && (app.postLogoutRedirectURIs.length || app.groups.length || app.skipConsent)));
  const check = (k: "skipConsent" | "mfa" | "restricted" | "public") => ({ checked: f[k], onCheckedChange: (v: boolean) => setF({ ...f, [k]: v }) });
  const shared = useQuery({ queryKey: sharedGroupsKey, queryFn: api.sharedGroups });
  const save = useMutation({
    meta: { error: false },
    mutationFn: async (): Promise<AppSecret | undefined> => {
      const set: AppSettings = {
        name: f.name,
        url: f.url.trim(),
        redirectURIs: filled(f.redirectURIs),
        postLogoutRedirectURIs: filled(f.postLogoutRedirectURIs),
        groups: filled(f.groups),
        skipConsent: f.skipConsent,
        mfa: f.mfa,
        restricted: f.restricted,
        allowedGroups: f.allowedGroups,
        poke: f.poke.trim(),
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
        <FloatingInput label={t("admin.appName")} required autoFocus autoComplete="off" {...text("name")} />
        {!app && <FloatingInput label={t("admin.clientId")} description={t("admin.appIdHint")} required autoComplete="off" {...text("id")} />}
        <ListInput
          label={t("admin.redirectURIs")}
          itemLabel={(i) => t("admin.redirectURIn", { n: i + 1 })}
          description={t("admin.urisHint")}
          type="url"
          required
          className="md:col-span-2"
          {...list("redirectURIs")}
        />
        <FloatingInput
          label={t("admin.appURL")}
          description={t("admin.appURLHint")}
          type="url"
          autoComplete="off"
          className="md:col-span-2"
          {...text("url")}
        />
        {app?.profile === "kipit" && (
          <FloatingInput
            label={t("admin.poke")}
            description={t("admin.pokeHint")}
            type="url"
            autoComplete="off"
            className="md:col-span-2"
            {...text("poke")}
          />
        )}
      </div>
      <div role="group" aria-label={t("admin.appAccess")} className="space-y-3">
        <p className="text-sm font-medium">{t("admin.appAccess")}</p>
        <CheckboxField label={t("admin.appMFA")} description={t("admin.appMFAHint")} {...check("mfa")} />
        <CheckboxField label={t("admin.restricted")} description={t("admin.restrictedHint")} {...check("restricted")} />
        {f.restricted && !!shared.data?.length && (
          <div role="group" aria-label={t("admin.allowedGroups")} className="space-y-3 pl-7">
            <p className="text-sm text-muted-foreground">{t("admin.allowedGroups")}</p>
            {shared.data.map((g) => (
              <CheckboxField
                key={g.name}
                label={g.name}
                description={t("admin.groupMembers", { count: g.members })}
                checked={f.allowedGroups.includes(g.name)}
                onCheckedChange={(on) => setF({ ...f, allowedGroups: on ? [...f.allowedGroups, g.name] : f.allowedGroups.filter((n) => n !== g.name) })}
              />
            ))}
          </div>
        )}
      </div>
      <Collapsible open={advanced} onOpenChange={setAdvanced} className="space-y-4">
        <CollapsibleTrigger asChild>
          <Button type="button" variant="link" size="sm" className="h-auto px-0 text-muted-foreground">
            {t("admin.appAdvanced")}
            <ChevronDown data-icon="inline-end" className={advanced ? "rotate-180 transition-transform" : "transition-transform"} />
          </Button>
        </CollapsibleTrigger>
        <CollapsibleContent className="space-y-4">
          <ListInput
            label={t("admin.postLogoutURIs")}
            itemLabel={(i) => t("admin.postLogoutURIn", { n: i + 1 })}
            description={t("admin.postLogoutHint")}
            type="url"
            {...list("postLogoutRedirectURIs")}
          />
          <ListInput
            label={t("admin.appGroupNames")}
            itemLabel={(i) => t("admin.appGroupN", { n: i + 1 })}
            description={t("admin.appGroupNamesHint")}
            {...list("groups")}
          />
          {/* Set once: a secret can't be added or taken away later. */}
          {!app && <CheckboxField label={t("admin.publicApp")} description={t("admin.publicAppHint")} {...check("public")} />}
          {app?.profile !== "kipit" && (
            <CheckboxField label={t("admin.skipConsent")} description={t("admin.skipConsentHint")} {...check("skipConsent")} />
          )}
        </CollapsibleContent>
      </Collapsible>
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
