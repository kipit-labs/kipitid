import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "@kipit-labs/kipitidy/button";
import { CardContent } from "@kipit-labs/kipitidy/card";
import { Checkbox } from "@kipit-labs/kipitidy/checkbox";
import { Loading } from "@kipit-labs/kipitidy/loading";

import { useAccounts } from "../context.js";
import { useErrorMessage } from "../errors.js";
import { Shell } from "../signin/shell.js";
import { useApi, useMe } from "../state.js";
import { useT } from "../t.js";
import type { AgentRequest } from "../types.gen.js";

const fields = ["response_type", "client_id", "redirect_uri", "state", "scope", "resource", "code_challenge", "code_challenge_method"] as const;

/** The request in the page's query, as the agent wrote it. */
function requestOf(search: string): AgentRequest {
  const query = new URLSearchParams(search);
  return Object.fromEntries(fields.map((f) => [f, query.get(f) ?? ""])) as Record<(typeof fields)[number], string>;
}

/** Where an AI agent (an MCP client) sends its person to be let in, at /connect-agent, signed in: who asks, where the
 * answer goes, and what for, each scope to grant or not. The name is only what the agent says: its host is what is
 * proven, so it shows too. */
export function ConnectAgent() {
  const { t } = useT();
  const { appName, agentScopes = {} } = useAccounts();
  const { email } = useMe();
  const api = useApi();
  const message = useErrorMessage();
  const [request] = useState(() => requestOf(window.location.search));
  const [refused, setRefused] = useState<string[]>([]);
  // The server fetches the agent's description each time: once is enough.
  const consent = useQuery({
    queryKey: ["agentConsent", request],
    queryFn: () => api.agentConsent(request),
    retry: false,
    staleTime: Infinity,
    gcTime: 0,
  });
  const answer = useMutation({
    meta: { error: false },
    mutationFn: (scopes: string[]) => api.answerAgent(request, scopes),
    onSuccess: ({ redirect }) => window.location.assign(redirect),
  });
  if (consent.isPending) return <Loading className="min-h-svh items-center" />;
  if (consent.isError)
    return (
      <Shell title={t("agents.failedTitle")}>
        <CardContent>
          <p role="alert" className="text-sm text-muted-foreground">
            {message(consent.error)}
          </p>
        </CardContent>
      </Shell>
    );
  const { name, host, redirectHost, local, scopes } = consent.data;
  const granted = scopes.filter((s) => !refused.includes(s));
  return (
    <Shell title={t("agents.connectTitle", { name, app: appName })} subtitle={t("agents.connectSubtitle", { email })}>
      <CardContent className="space-y-4">
        <p className="text-sm break-words">
          {t("agents.from", { host })} {local ? t("agents.toLocal") : t("agents.toHost", { host: redirectHost })}
        </p>
        <fieldset className="space-y-2">
          <legend className="mb-2 text-sm font-medium">{t("agents.may")}</legend>
          {scopes.map((s) => (
            <label key={s} className="flex min-h-8 items-center gap-2 text-sm">
              <Checkbox
                checked={!refused.includes(s)}
                onCheckedChange={(on) => setRefused(on === true ? refused.filter((r) => r !== s) : [...refused, s])}
              />
              {agentScopes[s] ?? s}
            </label>
          ))}
        </fieldset>
        {answer.error != null && (
          <p role="alert" className="text-sm text-destructive">
            {message(answer.error)}
          </p>
        )}
        <Button
          size="lg"
          className="h-11 w-full rounded-xl"
          disabled={!granted.length || answer.isPending}
          loading={answer.isPending && !!answer.variables?.length}
          onClick={() => answer.mutate(granted)}
        >
          {t("agents.allow")}
        </Button>
        <Button
          size="lg"
          variant="outline"
          className="h-11 w-full rounded-xl"
          disabled={answer.isPending}
          loading={answer.isPending && !answer.variables?.length}
          onClick={() => answer.mutate([])}
        >
          {t("agents.deny")}
        </Button>
      </CardContent>
    </Shell>
  );
}
