import { useQuery } from "@tanstack/react-query";
import { Ellipsis } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Badge } from "@kipit-labs/kipitidy/badge";
import { Button } from "@kipit-labs/kipitidy/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@kipit-labs/kipitidy/dropdown-menu";
import { PersonAvatar } from "@kipit-labs/kipitidy/person-avatar";
import { PersonRow } from "@kipit-labs/kipitidy/person-row";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@kipit-labs/kipitidy/table";

import { isAdmin, type User } from "@/lib/api";
import { authQuery } from "@/lib/auth";
import { formatDate } from "@/lib/format";

import { lastSignIn } from "./people";

/** What an admin may do to someone, each in a dialog. */
export type Action = "ban" | "unban" | "grant" | "revoke" | "link" | "recover";

type ListProps = { users: User[]; meID: string; onOpen: (u: User) => void; onAction: (u: User, a: Action) => void };

/** The people as a table, from md. A name opens the person's details. */
export function PeopleTable({ users, meID, onOpen, onAction }: ListProps) {
  const { t } = useTranslation();
  return (
    <Table aria-label={t("admin.users")} className="hidden md:table">
      <TableHeader>
        <TableRow>
          <TableHead>{t("auth.name")}</TableHead>
          <TableHead className="hidden lg:table-cell">{t("auth.email")}</TableHead>
          <TableHead>{t("admin.role")}</TableHead>
          <TableHead>{t("admin.mfa")}</TableHead>
          <TableHead>{t("admin.status")}</TableHead>
          <TableHead className="hidden 2xl:table-cell">{t("admin.joined")}</TableHead>
          <TableHead>{t("admin.lastSignIn")}</TableHead>
          <TableHead>
            <span className="sr-only">{t("admin.actionsColumn")}</span>
          </TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {users.map((u) => (
          <TableRow key={u.id}>
            <TableCell>
              <button
                type="button"
                title={u.name}
                className="flex max-w-56 items-center gap-2.5 rounded-md text-left font-medium outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring/50"
                onClick={() => onOpen(u)}
              >
                <PersonAvatar person={u} aria-hidden className="size-7 shrink-0" />
                <span className="truncate">{u.name}</span>
              </button>
            </TableCell>
            <TableCell className="hidden max-w-64 truncate text-muted-foreground lg:table-cell" title={u.email}>
              {u.email}
            </TableCell>
            <TableCell>{isAdmin(u) ? <Badge>{t("admin.admin")}</Badge> : <span className="text-muted-foreground">{t("admin.member")}</span>}</TableCell>
            <TableCell>
              <MFABadge user={u} />
            </TableCell>
            <TableCell>
              <Status user={u} />
            </TableCell>
            <TableCell className="hidden text-muted-foreground 2xl:table-cell">{formatDate(u.createdAt)}</TableCell>
            <TableCell className="text-muted-foreground">{lastSignIn(u, t("admin.never"))}</TableCell>
            <TableCell className="text-right">
              <PersonActions user={u} meID={meID} onAction={onAction} />
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

/** The people as rows, below md: the row opens the details, the menu the actions. */
export function PeopleRows({ users, meID, onOpen, onAction }: ListProps) {
  const { t } = useTranslation();
  return (
    <ul aria-label={t("admin.users")} className="divide-y md:hidden">
      {users.map((u) => (
        <li key={u.id} className="flex items-center gap-2 py-2.5 first:pt-0 last:pb-0">
          <button type="button" aria-label={u.name} className="min-w-0 flex-1 rounded-md text-left outline-none focus-visible:ring-3 focus-visible:ring-ring/50" onClick={() => onOpen(u)}>
            <PersonRow
              person={u}
              meta={
                <span className="flex flex-col gap-1">
                  <span className="truncate">{u.email}</span>
                  <span className="flex flex-wrap gap-1">
                    {isAdmin(u) && <Badge>{t("admin.admin")}</Badge>}
                    <MFABadge user={u} quiet />
                    {u.bannedAt && <Badge variant="destructive">{t("admin.banned")}</Badge>}
                  </span>
                  {u.bannedAt && u.banReason && <span className="truncate">{t("admin.banReasonShown", { reason: u.banReason })}</span>}
                </span>
              }
            />
          </button>
          <PersonActions user={u} meID={meID} onAction={onAction} />
        </li>
      ))}
    </ul>
  );
}

/** Green with a second factor; amber for an admin without one, who can't open the admin pages. quiet: nothing for
 * a member without one. */
export function MFABadge({ user, quiet }: { user: User; quiet?: boolean }) {
  const { t } = useTranslation();
  if (user.mfa) return <Badge variant="success">{t("admin.mfaOn")}</Badge>;
  if (isAdmin(user)) return <Badge variant="warning">{t("admin.mfaMissing")}</Badge>;
  return quiet ? null : <span className="text-muted-foreground">{t("admin.mfaOff")}</span>;
}

export function Status({ user }: { user: User }) {
  const { t } = useTranslation();
  if (!user.bannedAt) return <span className="text-muted-foreground">{t("admin.active")}</span>;
  return (
    <span className="flex flex-col items-start gap-0.5">
      <Badge variant="destructive">{t("admin.banned")}</Badge>
      {user.banReason && (
        <span className="max-w-40 truncate text-xs text-muted-foreground" title={user.banReason}>
          {t("admin.banReasonShown", { reason: user.banReason })}
        </span>
      )}
    </span>
  );
}

/** The menu of what an admin may do to someone; "You" on their own row. */
function PersonActions({ user: u, meID, onAction }: { user: User; meID: string; onAction: (u: User, a: Action) => void }) {
  const { t } = useTranslation();
  const passwordsOff = useQuery(authQuery).data?.passwordsOff;
  if (u.id === meID) return <span className="px-2 text-xs text-muted-foreground">{t("admin.you")}</span>;
  const pick = (a: Action) => () => onAction(u, a);
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button size="icon-sm" variant="ghost" aria-label={t("admin.actions", { name: u.name })}>
          <Ellipsis />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {!u.bannedAt && !isAdmin(u) && <DropdownMenuItem onSelect={pick("link")}>{t(passwordsOff ? "admin.passkeyLink" : "admin.passwordLink")}</DropdownMenuItem>}
        {!u.bannedAt && <DropdownMenuItem onSelect={pick("recover")}>{t("admin.recoveryLink")}</DropdownMenuItem>}
        {isAdmin(u) ? (
          <DropdownMenuItem onSelect={pick("revoke")}>{t("admin.revoke")}</DropdownMenuItem>
        ) : (
          !u.bannedAt && <DropdownMenuItem onSelect={pick("grant")}>{t("admin.grant")}</DropdownMenuItem>
        )}
        {u.bannedAt ? (
          <DropdownMenuItem onSelect={pick("unban")}>{t("admin.unban")}</DropdownMenuItem>
        ) : (
          !isAdmin(u) && (
            <DropdownMenuItem variant="destructive" onSelect={pick("ban")}>
              {t("admin.ban")}
            </DropdownMenuItem>
          )
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
