import { useInfiniteQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Button } from "@kipit-labs/kipitidy/button";
import { Loading } from "@kipit-labs/kipitidy/loading";
import { Section } from "@kipit-labs/kipitidy/section";

import { api, type AuditEvent, type AuditKind } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import { describeUserAgent } from "@/features/account/userAgent";

/** Events shown in red: failures, locks, bans. */
const alarming = new Set<AuditKind>(["sign_in_failed", "password_check_failed", "locked", "banned", "mfa_failed"]);

/** The server's page size: a shorter page is the last. */
const PAGE = 100;

/** The security events, newest first: sign-ins, failures, password changes, bans, admins. */
export function AdminAudit() {
  const { t } = useTranslation();
  const audit = useInfiniteQuery({
    queryKey: ["admin", "audit"],
    queryFn: ({ pageParam }) => api.audit(pageParam),
    initialPageParam: "",
    getNextPageParam: (last: AuditEvent[]) => (last.length < PAGE ? undefined : last[last.length - 1].id),
  });
  const events = audit.data?.pages.flat() ?? [];
  return (
    <Section title={t("admin.audit")} description={t("admin.auditDescription")}>
      {audit.isPending ? (
        <Loading className="py-4" />
      ) : (
        <ul aria-label={t("admin.audit")} className="divide-y">
          {events.map((e) => (
            <li key={e.id} className="py-2 first:pt-0 last:pb-0">
              <p className="text-sm">
                <span className={alarming.has(e.kind) ? "font-medium text-destructive" : "font-medium"}>
                  {t(`audit.kinds.${e.kind}`)}
                </span>{" "}
                {e.email}
                {e.detail && ` · ${e.detail}`}
              </p>
              <p className="text-xs text-muted-foreground">
                {[formatDateTime(e.at), e.actor && t("admin.by", { actor: e.actor }), e.ip, e.userAgent && describeUserAgent(e.userAgent).label]
                  .filter(Boolean)
                  .join(" · ")}
              </p>
            </li>
          ))}
        </ul>
      )}
      {audit.hasNextPage && (
        <Button variant="outline" className="w-full" loading={audit.isFetchingNextPage} onClick={() => audit.fetchNextPage()}>
          {t("admin.more")}
        </Button>
      )}
    </Section>
  );
}
