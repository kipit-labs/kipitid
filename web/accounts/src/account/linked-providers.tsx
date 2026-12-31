import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link2, Unlink } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";
import { SettingRow } from "@kipit-labs/kipitidy/settings-group";

import type { ProviderButton } from "../api.js";
import { useErrorMessage } from "../errors.js";
import { useFormat } from "../format-hooks.js";
import { accountsKeys, useApi, useAuthState, useExternalError, useIdentities, useStartExternal } from "../state.js";
import { useT } from "../t.js";
import type { IdentityView } from "../types.gen.js";
import { ConfirmPassword } from "./confirm-password.js";
import { Rows } from "./rows.js";

type Open = { action: "link"; provider: ProviderButton } | { action: "unlink"; identity: IdentityView };

/** The accounts at external providers that sign in to this one. Linking and unlinking take the password, when the
 * account has one, and a recent second factor, when it has one. */
export function LinkedProviders() {
  const { t } = useT();
  const api = useApi();
  const format = useFormat();
  const errorMessage = useErrorMessage();
  const providers = useAuthState().data?.providers ?? [];
  const ids = useIdentities();
  const returned = useExternalError();
  const [open, setOpen] = useState<Open | null>(null);
  const link = useStartExternal(({ provider, password }: { provider: string; password: string }) => api.link(provider, password));
  if (!ids.data || (!providers.length && !ids.data.identities.length)) return null;
  const { password, identities } = ids.data;
  return (
    <Rows>
      <div className="space-y-3">
        <SettingRow label={t("external.title")} value={identities.length === 0 && t("external.none")} hint={t("external.description")}>
          {providers.length > 0 && (
            <div className="flex max-w-44 flex-col items-end gap-2">
              {providers.map((p) => (
                <Button
                  key={p.id}
                  size="sm"
                  variant="outline"
                  className="max-w-full"
                  loading={link.isPending && link.variables.provider === p.id}
                  onClick={() => (password ? setOpen({ action: "link", provider: p }) : link.mutate({ provider: p.id, password: "" }))}
                >
                  <Link2 data-icon="inline-start" />
                  <span className="truncate">{t("external.link", { name: p.name })}</span>
                </Button>
              ))}
            </div>
          )}
        </SettingRow>
        {identities.length > 0 && (
          <ul aria-label={t("external.title")} className="divide-y rounded-lg border">
            {identities.map((i) => (
              <li key={i.id} className="flex items-center gap-3 px-3 py-2.5">
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-medium">{i.provider}</p>
                  <p className="truncate text-xs text-muted-foreground">
                    {i.email && `${i.email}\u2003`}
                    {i.lastUsedAt ? t("external.used", { when: format.relative(i.lastUsedAt) }) : t("external.linked", { when: format.relative(i.createdAt) })}
                  </p>
                </div>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label={t("external.unlinkOf", { name: i.provider })}
                  className="text-muted-foreground hover:text-destructive"
                  onClick={() => setOpen({ action: "unlink", identity: i })}
                >
                  <Unlink />
                </Button>
              </li>
            ))}
          </ul>
        )}
        {(returned ?? (open === null && link.error)) && (
          <p role="alert" className="text-sm text-destructive">
            {errorMessage(returned ?? link.error)}
          </p>
        )}
      </div>
      <Dialog open={open !== null} onOpenChange={(o) => !o && setOpen(null)}>
        <DialogContent className="sm:max-w-md">
          {open?.action === "link" && (
            <ConfirmPassword
              title={t("external.linkTitle", { name: open.provider.name })}
              description={t("external.linkDescription", { name: open.provider.name })}
              submit={t("external.continue")}
              pending={link.isPending}
              error={link.isError ? errorMessage(link.error) : null}
              onSubmit={(pw) => link.mutate({ provider: open.provider.id, password: pw })}
            />
          )}
          {open?.action === "unlink" && <UnlinkIdentity identity={open.identity} password={password} onDone={() => setOpen(null)} />}
        </DialogContent>
      </Dialog>
    </Rows>
  );
}

/** Unlinks identity, with the password when the account has one. */
function UnlinkIdentity({ identity, password, onDone }: { identity: IdentityView; password: boolean; onDone: () => void }) {
  const { t } = useT();
  const api = useApi();
  const errorMessage = useErrorMessage();
  const qc = useQueryClient();
  const unlink = useMutation({
    meta: { error: false },
    mutationFn: (pw: string) => api.unlink(identity.id, pw),
    onSuccess: () => {
      toast.success(t("external.unlinked", { name: identity.provider }));
      void qc.invalidateQueries({ queryKey: accountsKeys.identities });
      onDone();
    },
  });
  const title = t("external.unlinkTitle", { name: identity.provider });
  const error = unlink.isError ? errorMessage(unlink.error) : null;
  if (password)
    return (
      <ConfirmPassword
        title={title}
        description={t("external.unlinkDescription")}
        submit={t("external.unlink")}
        destructive
        pending={unlink.isPending}
        error={error}
        onSubmit={(pw) => unlink.mutate(pw)}
      />
    );
  return (
    <>
      <DialogHeader>
        <DialogTitle>{title}</DialogTitle>
        <DialogDescription>{t("external.unlinkDescription")}</DialogDescription>
      </DialogHeader>
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      <DialogFooter>
        <Button variant="destructive" loading={unlink.isPending} onClick={() => unlink.mutate("")}>
          {t("external.unlink")}
        </Button>
      </DialogFooter>
    </>
  );
}
