import { ScrollText } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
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

import { isAdmin, type User } from "@/lib/api";
import { formatDateTime } from "@/lib/format";

import { AppGroups } from "./AppGroups";
import { MFABadge, Status } from "./PeopleList";
import { lastSignIn } from "./people";

/** Someone's details, with the way to their events in the audit log: a bottom sheet on a phone, a side panel from md. */
export function PersonSheet({ user, onClose }: { user: User | null; onClose: () => void }) {
  const { t } = useTranslation();
  return (
    <ResponsiveSheet open={!!user} onOpenChange={(o) => !o && onClose()}>
      <ResponsiveSheetContent desktop="right" showCloseButton={false}>
        {user && (
          <>
            <ResponsiveSheetHeader className="flex-row items-center gap-3 pr-4">
              <PersonAvatar person={user} className="size-10" />
              <div className="min-w-0">
                <ResponsiveSheetTitle className="truncate">{user.name}</ResponsiveSheetTitle>
                <ResponsiveSheetDescription className="truncate">{user.email}</ResponsiveSheetDescription>
              </div>
            </ResponsiveSheetHeader>
            <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-3 px-4 text-sm">
              <Detail term={t("admin.role")}>{isAdmin(user) ? <Badge>{t("admin.admin")}</Badge> : t("admin.member")}</Detail>
              <Detail term={t("admin.mfa")}>
                <MFABadge user={user} />
              </Detail>
              <Detail term={t("admin.status")}>
                <Status user={user} />
              </Detail>
              <Detail term={t("admin.joined")}>{formatDateTime(user.createdAt)}</Detail>
              <Detail term={t("admin.lastSignIn")}>
                {user.lastSignInAt ? <span title={formatDateTime(user.lastSignInAt)}>{lastSignIn(user, "")}</span> : t("admin.never")}
              </Detail>
            </dl>
            <AppGroups key={user.id} user={user} />
            <ResponsiveSheetFooter>
              <ResponsiveSheetClose asChild>
                <Button variant="outline" className="max-md:order-last">
                  {t("common.close")}
                </Button>
              </ResponsiveSheetClose>
              <Button asChild>
                <Link to={`/admin/audit?email=${encodeURIComponent(user.email)}`}>
                  <ScrollText data-icon="inline-start" />
                  {t("admin.seeInAudit")}
                </Link>
              </Button>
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
