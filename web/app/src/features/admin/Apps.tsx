import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AppWindow, Plus } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Badge } from "@kipit-labs/kipitidy/badge";
import { Button } from "@kipit-labs/kipitidy/button";
import { ConfirmDialog } from "@kipit-labs/kipitidy/confirm-dialog";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";
import { EmptyState } from "@kipit-labs/kipitidy/empty-state";
import { PageHeader } from "@kipit-labs/kipitidy/page-header";
import { Section } from "@kipit-labs/kipitidy/section";
import { Switch } from "@kipit-labs/kipitidy/switch";
import { ListState } from "@kipit-labs/accounts";

import { AppLogo } from "@/features/apps/AppLogo";
import { api, type AdminApp } from "@/lib/api";
import { hostOf } from "@/lib/apps";

import { AppCalls } from "./AppCalls";
import { AppForm, type AppSecret, AppSecretView } from "./AppForm";
import { LogoPicker } from "./LogoPicker";

const appsKey = ["admin", "clients"];

/** The apps signing in through kipitid: those of KIPITID_CLIENTS, read-only, and those made here. */
export function AdminApps() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [form, setForm] = useState<AdminApp | "new">();
  const [made, setMade] = useState<AppSecret>();
  const [logoOf, setLogoOf] = useState<string>();
  const [callsOf, setCallsOf] = useState<string>();
  const apps = useQuery({ queryKey: appsKey, queryFn: api.clients });
  // Their groups are the ones an admin may grant.
  const changed = () => Promise.all([appsKey, ["open-apps"], ["admin", "groups"]].map((queryKey) => qc.invalidateQueries({ queryKey })));
  const rotate = useMutation({
    meta: { error: t("admin.saveFailed") },
    mutationFn: (a: AdminApp) => api.rotateClientSecret(a.id),
    onSuccess: ({ secret }, a) => {
      setMade({ id: a.id, secret });
      void changed();
    },
  });
  const endRotation = useMutation({
    meta: { error: t("admin.saveFailed") },
    mutationFn: (a: AdminApp) => api.endClientRotation(a.id),
    onSuccess: (_, a) => {
      toast.success(t("admin.oldSecretRetired", { name: a.name }));
      void changed();
    },
  });
  const remove = useMutation({
    meta: { error: t("admin.saveFailed") },
    mutationFn: (a: AdminApp) => api.removeClient(a.id),
    onSuccess: (_, a) => {
      toast.success(t("admin.appRemoved", { name: a.name }));
      void changed();
    },
  });
  const theme = useMutation({
    meta: { error: t("admin.saveFailed") },
    mutationFn: ({ a, on }: { a: AdminApp; on: boolean }) => api.setClientTheme(a.id, on),
    onSuccess: (_, { a, on }) => {
      toast.success(t(on ? "admin.appThemeOn" : "admin.appThemeOff", { name: a.name }));
      return qc.invalidateQueries({ queryKey: appsKey });
    },
  });
  const kipitApps = apps.data?.filter((a) => a.profile === "kipit") ?? [];
  const caller = kipitApps.find((a) => a.id === callsOf);
  const nameOf = (id: string) => apps.data?.find((a) => a.id === id)?.name ?? id;
  const withLogo = apps.data?.find((a) => a.id === logoOf);
  const addButton = (
    <Button onClick={() => setForm("new")}>
      <Plus data-icon="inline-start" />
      {t("admin.addAppOpen")}
    </Button>
  );
  return (
    <div className="space-y-6">
      <PageHeader title={t("admin.appList")} description={t("admin.appsDescription")} actions={apps.data?.length ? addButton : undefined} />
      {apps.data?.length === 0 ? (
        <EmptyState icon={AppWindow} title={t("admin.noApps")} description={t("admin.noAppsHint")} action={addButton} />
      ) : (
        <Section>
          <ListState query={apps} rows={2} />
          {apps.data && (
            <ul aria-label={t("admin.appList")} className="divide-y">
              {apps.data.map((a) => (
                <li key={a.id} aria-label={a.name} className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3 first:pt-0 last:pb-0">
                  <button
                    type="button"
                    aria-label={t("admin.appLogoOf", { name: a.name })}
                    className="rounded-lg outline-none hover:opacity-80 focus-visible:ring-3 focus-visible:ring-ring/50"
                    onClick={() => setLogoOf(a.id)}
                  >
                    <AppLogo app={a} className="size-9 text-base" />
                  </button>
                  <div className="min-w-0 flex-1 basis-56">
                    <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
                      {a.name}
                      {a.env && <Badge variant="secondary">{t("admin.appFromEnv")}</Badge>}
                      {a.provisioned && <Badge variant="secondary">{t("admin.appProvisioned")}</Badge>}
                      {a.public && <Badge variant="outline">{t("admin.publicApp")}</Badge>}
                      {a.mfa && <Badge variant="outline">{t("admin.appMFA")}</Badge>}
                      {a.restricted && <Badge variant="outline">{t("admin.restricted")}</Badge>}
                      {a.skipConsent && <Badge variant="outline">{t("admin.skipConsent")}</Badge>}
                      {a.secrets > 1 && <Badge variant="warning">{t("admin.twoSecrets")}</Badge>}
                      {a.noBlocks && <Badge variant="warning">{t("admin.noBlocks")}</Badge>}
                    </p>
                    <p className="truncate text-xs text-muted-foreground">
                      {a.id}&emsp;{a.redirectURIs.map(hostOf).join(", ")}
                    </p>
                    {a.calls.length > 0 && (
                      <p className="text-xs text-muted-foreground">{t("admin.callsUses", { apps: a.calls.map((c) => nameOf(c.app)).join(", ") })}</p>
                    )}
                    {a.noBlocks && <p className="text-xs text-muted-foreground">{t("admin.noBlocksHint")}</p>}
                  </div>
                  {a.profile === "kipit" && (
                    <label className="flex items-center gap-2 text-sm text-muted-foreground">
                      <Switch
                        aria-label={t("admin.appThemeOf", { name: a.name })}
                        checked={a.theme}
                        disabled={theme.isPending}
                        onCheckedChange={(on) => theme.mutate({ a, on })}
                      />
                      {t("admin.appTheme")}
                    </label>
                  )}
                  {a.profile === "kipit" && kipitApps.length > 1 && (
                    <Button size="sm" variant="outline" aria-label={t("admin.callsOf", { name: a.name })} onClick={() => setCallsOf(a.id)}>
                      {t("admin.calls")}
                    </Button>
                  )}
                  {!a.env && (
                    <div className="flex flex-wrap gap-2">
                      <Button size="sm" variant="outline" aria-label={t("admin.editAppOf", { name: a.name })} onClick={() => setForm(a)}>
                        {t("admin.editApp")}
                      </Button>
                      {!a.public && (
                        <ConfirmDialog
                          trigger={
                            <Button size="sm" variant="outline" aria-label={t("admin.newSecretOf", { name: a.name })}>
                              {t("admin.newSecret")}
                            </Button>
                          }
                          title={t("admin.newSecretTitle", { name: a.name })}
                          description={t("admin.newSecretDescription")}
                          confirmLabel={t("admin.newSecret")}
                          cancelLabel={t("common.cancel")}
                          destructive={false}
                          onConfirm={() => rotate.mutate(a)}
                        />
                      )}
                      {a.secrets > 1 && (
                        <ConfirmDialog
                          trigger={
                            <Button size="sm" variant="outline" aria-label={t("admin.retireSecretOf", { name: a.name })}>
                              {t("admin.retireSecret")}
                            </Button>
                          }
                          title={t("admin.retireSecretTitle", { name: a.name })}
                          description={t("admin.retireSecretDescription")}
                          confirmLabel={t("admin.retireSecret")}
                          cancelLabel={t("common.cancel")}
                          onConfirm={() => endRotation.mutate(a)}
                        />
                      )}
                      <ConfirmDialog
                        trigger={
                          <Button size="sm" variant="destructive" aria-label={t("admin.removeAppOf", { name: a.name })}>
                            {t("admin.removeApp")}
                          </Button>
                        }
                        title={t("admin.removeAppTitle", { name: a.name })}
                        description={t("admin.removeAppDescription")}
                        confirmLabel={t("admin.removeApp")}
                        cancelLabel={t("common.cancel")}
                        onConfirm={() => remove.mutate(a)}
                      />
                    </div>
                  )}
                </li>
              ))}
            </ul>
          )}
        </Section>
      )}
      <Dialog open={!!form} onOpenChange={(open) => !open && setForm(undefined)}>
        <DialogContent className="sm:max-w-2xl">
          {form && (
            <AppForm
              app={form === "new" ? undefined : form}
              onSaved={(secret) => {
                setForm(undefined);
                setMade(secret);
                if (!secret) toast.success(t("admin.appSaved"));
                void changed();
              }}
            />
          )}
        </DialogContent>
      </Dialog>
      <Dialog open={!!caller} onOpenChange={(open) => !open && setCallsOf(undefined)}>
        <DialogContent className="sm:max-w-xl">
          {caller && <AppCalls app={caller} others={kipitApps.filter((a) => a.id !== caller.id)} listKey={appsKey} />}
        </DialogContent>
      </Dialog>
      <Dialog open={!!withLogo} onOpenChange={(open) => !open && setLogoOf(undefined)}>
        <DialogContent>
          {withLogo && (
            <>
              <DialogHeader>
                <DialogTitle>{t("admin.appLogoOf", { name: withLogo.name })}</DialogTitle>
                <DialogDescription>{t("admin.appLogoDescription")}</DialogDescription>
              </DialogHeader>
              <LogoPicker
                preview={<AppLogo app={withLogo} className="mb-1.5" />}
                hint={t("admin.appLogoHint")}
                has={!!withLogo.logo}
                upload={(file) => api.setClientLogo(withLogo.id, file)}
                remove={() => api.removeClientLogo(withLogo.id)}
                onSaved={() => {
                  toast.success(t("admin.appSaved"));
                  void qc.invalidateQueries({ queryKey: ["open-apps"] });
                  return void qc.invalidateQueries({ queryKey: appsKey });
                }}
              />
            </>
          )}
        </DialogContent>
      </Dialog>
      {/* Unmounts when closed: the secret doesn't stay. */}
      <Dialog open={!!made} onOpenChange={(open) => !open && setMade(undefined)}>
        <DialogContent>{made && <AppSecretView made={made} onDone={() => setMade(undefined)} />}</DialogContent>
      </Dialog>
    </div>
  );
}
