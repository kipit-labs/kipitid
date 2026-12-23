import { ScrollText } from "lucide-react";
import type { ReactNode } from "react";
import { Badge } from "@kipit-labs/kipitidy/badge";
import { Button } from "@kipit-labs/kipitidy/button";
import { PersonAvatar } from "@kipit-labs/kipitidy/person-avatar";
import {
  ResponsiveSheet,
  ResponsiveSheetClose,
  ResponsiveSheetContent,
  ResponsiveSheetDescription,
  ResponsiveSheetFooter,
  ResponsiveSheetHeader,
  ResponsiveSheetTitle,
} from "@kipit-labs/kipitidy/responsive-sheet";

import { useAccounts, useLink, usePaths } from "../context.js";
import { useFormat } from "../format-hooks.js";
import { isAdmin } from "../people.js";
import { useT } from "../t.js";
import type { Account } from "../types.gen.js";
import { Groups } from "./groups.js";
import { EmailLine, MFABadge, Status } from "./people-list.js";

/** Someone's details (children: the app's own), with the way to their events in the audit log: a bottom sheet on a phone, a side panel from md. */
export function PersonSheet({ user, onClose, children }: { user: Account | null; onClose: () => void; children?: ReactNode }) {
  const { t } = useT();
  const format = useFormat();
  const { audit } = usePaths();
  const { home: provider, picture } = useAccounts();
  const home = provider?.name ?? t("admin.mfaProvider");
  return (
    <ResponsiveSheet open={!!user} onOpenChange={(o) => !o && onClose()}>
      <ResponsiveSheetContent desktop="right" showCloseButton={false}>
        {user && (
          <>
            <ResponsiveSheetHeader className="flex-row items-center gap-3 pr-4">
              <PersonAvatar person={user} src={picture?.(user)} className="size-10" />
              <div className="min-w-0">
                <ResponsiveSheetTitle className="truncate">{user.name}</ResponsiveSheetTitle>
                <ResponsiveSheetDescription className="truncate"><EmailLine user={user} /></ResponsiveSheetDescription>
              </div>
            </ResponsiveSheetHeader>
            <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-3 px-4 text-sm">
              <Detail term={t("admin.role")}>{isAdmin(user) ? <Badge>{t("admin.admin")}</Badge> : t("admin.member")}</Detail>
              <Detail term={t("admin.mfa")}>
                <MFABadge user={user} full />
              </Detail>
              <Detail term={t("admin.status")}>
                <Status user={user} full />
              </Detail>
              <Detail term={t("admin.joined")}>{format.dateTime(user.createdAt)}</Detail>
              <Detail term={t("admin.lastSignIn")}>
                {user.lastSignInAt ? <span title={format.dateTime(user.lastSignInAt)}>{format.relative(user.lastSignInAt)}</span> : t("admin.never")}
              </Detail>
            </dl>
            {user.atProvider && <p className="px-4 text-sm text-muted-foreground">{t("admin.atProvider", { home })}</p>}
            {children}
            {user.email && <Groups key={user.id} user={user} />}
            <ResponsiveSheetFooter>
              <ResponsiveSheetClose asChild>
                <Button variant="outline" className="max-md:order-last">
                  {t("common.close")}
                </Button>
              </ResponsiveSheetClose>
              {audit && user.email && <AuditLink href={audit(user.email)} />}
            </ResponsiveSheetFooter>
          </>
        )}
      </ResponsiveSheetContent>
    </ResponsiveSheet>
  );
}

function Detail({ term, children }: { term: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-muted-foreground">{term}</dt>
      <dd className="min-w-0">{children}</dd>
    </>
  );
}

function AuditLink({ href }: { href: string }) {
  const { t } = useT();
  return (
    <Button asChild>
      <a {...useLink(href)}>
        <ScrollText data-icon="inline-start" />
        {t("admin.seeInAudit")}
      </a>
    </Button>
  );
}
