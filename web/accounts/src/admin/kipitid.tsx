import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { ConfirmDialog } from "@kipit-labs/kipitidy/confirm-dialog";
import { Input } from "@kipit-labs/kipitidy/input";
import { Section } from "@kipit-labs/kipitidy/section";

import { ApiError } from "../api.js";
import { useErrorMessage, useErrorToast } from "../errors.js";
import { useFormat } from "../format-hooks.js";
import { ListState } from "../list-state.js";
import { accountsKeys, connectResult, useApi } from "../state.js";
import { useT } from "../t.js";

/** Connects the app to a kipitid from its admin pages: the admin names it, approves the app there, and comes back
 * here; the app runs on it from its next start. A connection the app's environment sets is shown, not changed. */
export function KipitidConnection() {
  const { t } = useT();
  const api = useApi();
  const qc = useQueryClient();
  const format = useFormat();
  const errorMessage = useErrorMessage();
  const toastError = useErrorToast();
  const [issuer, setIssuer] = useState("");
  const [back] = useState(() => connectResult(window.location.search));
  const link = useQuery({ queryKey: accountsKeys.kipitid, queryFn: api.kipitidLink });
  useEffect(() => {
    // t changes at each render: the id keeps it one toast.
    if (back.connected) toast.success(t("admin.kipitidConnected"), { id: "kipitid-connected" });
    if (!back.connected && !back.code) return;
    const { pathname, hash } = window.location;
    window.history.replaceState(window.history.state, "", pathname + back.search + hash);
  }, [back, t]);
  const connect = useMutation({
    meta: { error: false },
    mutationFn: () => api.connectKipitid(issuer, window.location.pathname),
    onSuccess: ({ redirect }) => window.location.assign(redirect),
  });
  const disconnect = useMutation({
    meta: { error: false },
    onError: toastError(t("admin.saveFailed")),
    mutationFn: api.disconnectKipitid,
    onSuccess: () => {
      toast.success(t("admin.kipitidDisconnected"));
      void qc.invalidateQueries({ queryKey: accountsKeys.kipitid });
    },
  });
  const error = connect.error ?? (back.code ? new ApiError(400, back.code, { code: back.code }) : null);
  const l = link.data;
  return (
    <Section title={t("admin.kipitid")} description={t("admin.kipitidDescription")}>
      <ListState query={link} rows={1} />
      {l &&
        (l.issuer ? (
          <div className="space-y-3 text-sm">
            <p className="break-words">
              {t("admin.kipitidAt")} <span className="font-mono">{l.issuer}</span>
              {l.clientId && (
                <>
                  {" "}
                  {t("admin.kipitidAs")} <span className="font-mono">{l.clientId}</span>
                </>
              )}
            </p>
            {l.at && <p className="text-muted-foreground">{t("admin.kipitidSince", { date: format.dateTime(l.at) })}</p>}
            {l.env && <p className="text-muted-foreground">{t("admin.kipitidEnv")}</p>}
            {l.pending && (
              <p role="status" className="font-medium">
                {t("admin.kipitidPending")}
              </p>
            )}
            {l.synced && !l.env && <p className="text-muted-foreground">{t("admin.kipitidSynced")}</p>}
            {!l.env && !l.synced && (
              <ConfirmDialog
                trigger={
                  <Button size="sm" variant="destructive" loading={disconnect.isPending}>
                    {t("admin.kipitidDisconnect")}
                  </Button>
                }
                title={t("admin.kipitidDisconnectTitle")}
                description={t("admin.kipitidDisconnectDescription")}
                confirmLabel={t("admin.kipitidDisconnect")}
                cancelLabel={t("common.cancel")}
                onConfirm={() => disconnect.mutate()}
              />
            )}
          </div>
        ) : (
          <form
            className="flex flex-wrap items-center gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              connect.mutate();
            }}
          >
            <Input
              required
              autoComplete="url"
              autoCapitalize="none"
              spellCheck={false}
              aria-label={t("admin.kipitidAddress")}
              placeholder="id.example.com"
              className="min-w-0 flex-1 sm:max-w-80"
              value={issuer}
              onChange={(e) => setIssuer(e.target.value)}
            />
            <Button type="submit" loading={connect.isPending}>
              {t("admin.kipitidConnect")}
            </Button>
          </form>
        ))}
      {error && (
        <p role="alert" className="mt-3 text-sm text-destructive">
          {errorMessage(error)}
        </p>
      )}
    </Section>
  );
}
