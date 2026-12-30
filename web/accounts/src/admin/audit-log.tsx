import { useInfiniteQuery } from "@tanstack/react-query";
import { SearchX } from "lucide-react";
import { useMemo } from "react";
import { Button } from "@kipit-labs/kipitidy/button";
import { EmptyState } from "@kipit-labs/kipitidy/empty-state";
import { Section } from "@kipit-labs/kipitidy/section";
import { useIsMobile } from "@kipit-labs/kipitidy/use-mobile";

import { useAccounts, useGo } from "../context.js";
import { ListState } from "../list-state.js";
import { Page } from "../page.js";
import { accountsKeys, useApi } from "../state.js";
import { useT } from "../t.js";
import type { AuditEvent } from "../types.gen.js";
import { AuditDays, AuditTable, type AddFilter } from "./audit-entries.js";
import { AuditFilterBar, AuditFilterSheet } from "./audit-filters.js";
import { AuditKindsContext, moduleAuditKinds, type AuditKindInfo } from "./audit-kinds.js";
import { apiQuery, countFilters, noFilters, readFilters, writeFilters, type AuditFilters } from "./audit.js";

/** The server's page size (accounts.AuditPage): a shorter page is the last. */
const PAGE = 100;

export type AuditLogProps = {
  /** The page's query string, from the app's router (useLocation().search): it holds the filters, so a view is a link. */
  search: string;
  /** The kinds the app logs itself (accounts.Options.AuditKinds). */
  kinds?: readonly AuditKindInfo[];
};

/** The security events, newest first, filtered by the page's query string. */
export function AuditLog({ search, kinds: own }: AuditLogProps) {
  const { t } = useT();
  const api = useApi();
  const go = useGo();
  const agents = !!useAccounts().agentScopes;
  const mobile = useIsMobile();
  const kinds = [...moduleAuditKinds(t, agents), ...(own ?? [])];
  const known = kinds.map((k) => k.kind).join();
  const filters = useMemo(() => readFilters(new URLSearchParams(search), known.split(",")), [search, known]);
  const set = (f: AuditFilters) => {
    const query = writeFilters(f).toString();
    go(window.location.pathname + (query && `?${query}`), { replace: true });
  };
  const add: AddFilter = (f) => set({ ...filters, ...f, kind: f.kind ? [...new Set([...filters.kind, ...f.kind])] : filters.kind });
  const audit = useInfiniteQuery({
    queryKey: [...accountsKeys.audit, writeFilters(filters).toString()],
    queryFn: ({ pageParam }) => api.audit(apiQuery(filters, pageParam)),
    initialPageParam: "",
    getNextPageParam: (last: AuditEvent[]) => (last.length < PAGE ? undefined : last[last.length - 1].id),
  });
  const events = audit.data?.pages.flat() ?? [];
  const Filters = mobile ? AuditFilterSheet : AuditFilterBar;
  const filtered = countFilters(filters, kinds.filter((k) => k.alarming).map((k) => k.kind)) > 0;
  return (
    <AuditKindsContext value={kinds}>
      <Page title={t("audit.title")} description={t("audit.description")}>
        <Section plain>
          <Filters filters={filters} set={set} />
          {audit.isError || audit.isPending ? (
            <ListState query={audit} rows={6} />
          ) : events.length === 0 ? (
            <EmptyState
              icon={SearchX}
              title={filtered ? t("audit.nothingMatches") : t("audit.nothingYet")}
              description={filtered ? t("audit.nothingMatchesHint") : undefined}
              action={
                filtered && (
                  <Button variant="outline" onClick={() => set(noFilters)}>
                    {t("audit.clear")}
                  </Button>
                )
              }
            />
          ) : (
            <div className="@container">
              <AuditTable events={events} label={t("audit.title")} add={add} />
              <AuditDays events={events} label={t("audit.title")} add={add} />
            </div>
          )}
          {audit.hasNextPage && (
            <Button variant="outline" className="w-full" loading={audit.isFetchingNextPage} onClick={() => audit.fetchNextPage()}>
              {t("audit.more")}
            </Button>
          )}
        </Section>
      </Page>
    </AuditKindsContext>
  );
}
