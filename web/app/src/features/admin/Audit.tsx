import { useInfiniteQuery } from "@tanstack/react-query";
import { SearchX } from "lucide-react";
import { useCallback, useMemo } from "react";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router";
import { Button } from "@kipit-labs/kipitidy/button";
import { EmptyState } from "@kipit-labs/kipitidy/empty-state";
import { Section } from "@kipit-labs/kipitidy/section";
import { Skeleton } from "@kipit-labs/kipitidy/skeleton";
import { useIsMobile } from "@kipit-labs/kipitidy/use-mobile";

import { api, type AuditEvent } from "@/lib/api";
import { errorMessage } from "@/lib/errors";

import { AuditDays, AuditTable, type AddFilter } from "./AuditEntries";
import { AuditFilterBar, AuditFilterSheet } from "./AuditFilters";
import { activeFilters, apiQuery, noFilters, readFilters, writeFilters, type AuditFilters } from "./auditLog";

/** The server's page size: a shorter page is the last. */
const PAGE = 100;

/** The security events, newest first, filtered by the page's query string (so a view is a link). */
export function AdminAudit() {
  const { t } = useTranslation();
  const mobile = useIsMobile();
  const [params, setParams] = useSearchParams();
  const filters = useMemo(() => readFilters(params), [params]);
  const set = useCallback((f: AuditFilters) => setParams(writeFilters(f), { replace: true }), [setParams]);
  const add: AddFilter = (f) => set({ ...filters, ...f, kind: f.kind ? [...new Set([...filters.kind, ...f.kind])] : filters.kind });
  const audit = useInfiniteQuery({
    queryKey: ["admin", "audit", writeFilters(filters).toString()],
    queryFn: ({ pageParam }) => api.audit(apiQuery(filters, pageParam)),
    initialPageParam: "",
    getNextPageParam: (last: AuditEvent[]) => (last.length < PAGE ? undefined : last[last.length - 1].id),
  });
  const events = audit.data?.pages.flat() ?? [];
  const Filters = mobile ? AuditFilterSheet : AuditFilterBar;
  const Entries = mobile ? AuditDays : AuditTable;
  const filtered = activeFilters(filters) > 0;
  return (
    <Section title={t("admin.audit")} description={t("admin.auditDescription")}>
      <Filters filters={filters} set={set} />
      {audit.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {errorMessage(audit.error)}
        </p>
      ) : audit.isPending ? (
        <div className="space-y-3" aria-busy>
          {Array.from({ length: 6 }, (_, i) => (
            <Skeleton key={i} className="h-9 w-full" />
          ))}
        </div>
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
        <Entries events={events} label={t("admin.audit")} add={add} />
      )}
      {audit.hasNextPage && (
        <Button variant="outline" className="w-full" loading={audit.isFetchingNextPage} onClick={() => audit.fetchNextPage()}>
          {t("admin.more")}
        </Button>
      )}
    </Section>
  );
}
