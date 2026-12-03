import type { UseQueryResult } from "@tanstack/react-query";
import { Button } from "@kipit-labs/kipitidy/button";
import { Skeleton } from "@kipit-labs/kipitidy/skeleton";

import { useErrorMessage } from "./errors.js";
import { useT } from "./t.js";

type ListQuery = Pick<UseQueryResult<unknown>, "isError" | "error" | "isPending" | "isFetching" | "refetch">;

/** A list's place while it loads (skeleton rows) or after it failed to (why, and a retry); null once it has data. */
export function ListState({ query, rows = 3 }: { query: ListQuery; rows?: number }) {
  const { t } = useT();
  const message = useErrorMessage();
  if (query.isError)
    return (
      <div role="alert" className="flex flex-col items-center gap-3 py-8 text-center">
        <p className="text-sm text-muted-foreground">
          {t("common.loadFailed")} {message(query.error)}
        </p>
        <Button variant="outline" size="sm" loading={query.isFetching} onClick={() => query.refetch()}>
          {t("common.retry")}
        </Button>
      </div>
    );
  if (!query.isPending) return null;
  return (
    <ul aria-busy="true" aria-label={t("common.loading")} className="divide-y">
      {Array.from({ length: rows }, (_, i) => (
        <li key={i} className="flex items-center gap-3 py-3 first:pt-0 last:pb-0">
          <Skeleton className="size-8 rounded-full" />
          <div className="flex-1 space-y-1.5">
            <Skeleton className="h-3.5 w-1/3" />
            <Skeleton className="h-3 w-1/2" />
          </div>
        </li>
      ))}
    </ul>
  );
}
