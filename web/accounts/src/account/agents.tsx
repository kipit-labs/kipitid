import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Bot } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { SettingsGroup } from "@kipit-labs/kipitidy/settings-group";

import { useAccounts } from "../context.js";
import { useErrorToast } from "../errors.js";
import { useFormat } from "../format-hooks.js";
import { ListState } from "../list-state.js";
import { accountsKeys, useApi } from "../state.js";
import { useT } from "../t.js";

/** The AI agents the person let in (ConnectAgent), each with what it may do and a way to disconnect it. */
export function Agents() {
  const { t } = useT();
  const { appName, agentScopes = {} } = useAccounts();
  const api = useApi();
  const qc = useQueryClient();
  const format = useFormat();
  const toastError = useErrorToast();
  const agents = useQuery({ queryKey: accountsKeys.agents, queryFn: api.agents });
  const disconnect = useMutation({
    meta: { error: false },
    mutationFn: api.disconnectAgent,
    onSuccess: () => {
      toast.success(t("agents.disconnected"));
      void qc.invalidateQueries({ queryKey: accountsKeys.agents });
    },
    onError: toastError(t("agents.disconnectFailed")),
  });
  return (
    <SettingsGroup title={t("agents.title")} description={t("agents.description", { app: appName })}>
      <ListState query={agents} rows={1} />
      {agents.data?.length === 0 && (
        <p className="text-sm break-words text-muted-foreground">{t("agents.none", { url: `${window.location.origin}/mcp` })}</p>
      )}
      {!!agents.data?.length && (
        <ul aria-label={t("agents.title")} className="divide-y">
          {agents.data.map((a) => (
            <li key={a.id} className="flex items-center gap-3 py-2.5 first:pt-0 last:pb-0">
              <Bot className="size-4 shrink-0 text-muted-foreground" aria-hidden />
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm font-medium">{a.name}</p>
                <p className="text-xs text-muted-foreground">
                  {[a.host, ...a.scopes.map((s) => agentScopes[s] ?? s), a.lastUsedAt ? t("agents.active", { when: format.relative(a.lastUsedAt) }) : t("agents.never")].join("\u2003")}
                </p>
              </div>
              <Button
                variant="outline"
                size="sm"
                aria-label={t("agents.disconnectOne", { name: a.name })}
                disabled={disconnect.isPending}
                onClick={() => disconnect.mutate(a.id)}
              >
                {t("agents.disconnect")}
              </Button>
            </li>
          ))}
        </ul>
      )}
    </SettingsGroup>
  );
}
