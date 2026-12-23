import { Ellipsis } from "lucide-react";
import { Badge } from "@kipit-labs/kipitidy/badge";
import { Button } from "@kipit-labs/kipitidy/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@kipit-labs/kipitidy/dropdown-menu";
import { PersonAvatar } from "@kipit-labs/kipitidy/person-avatar";
import { PersonRow } from "@kipit-labs/kipitidy/person-row";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@kipit-labs/kipitidy/table";

import { useAccounts } from "../context.js";
import { useFormat } from "../format-hooks.js";
import { isAdmin, isBanned } from "../people.js";
import { useAuthState } from "../state.js";
import { useT } from "../t.js";
import type { Account } from "../types.gen.js";

/** What an admin may do to someone, each in a dialog. */
export type Action = "ban" | "unban" | "grant" | "revoke" | "link" | "recover" | "sessions" | "delete";

type ListProps = { users: Account[]; meID: string; onOpen: (u: Account) => void; onAction: (u: Account, a: Action) => void };

/** The people as a table, when its container (Members) has the room: an app's sidebar takes some of the screen. The name
 * and email give way first, then whole columns go, so the row's menu stays in view. A name opens the person's details,
 * which hold everything. */
export function PeopleTable({ users, meID, onOpen, onAction }: ListProps) {
  const { t } = useT();
  const { picture } = useAccounts();
  const format = useFormat();
  return (
    <Table aria-label={t("admin.users")} className="hidden @[38rem]:table">
      <TableHeader>
        <TableRow>
          <TableHead className="w-3/10">{t("auth.name")}</TableHead>
          <TableHead className="hidden w-1/4 @[50rem]:table-cell">{t("auth.email")}</TableHead>
          <TableHead>{t("admin.role")}</TableHead>
          <TableHead>{t("admin.mfa")}</TableHead>
          <TableHead>{t("admin.status")}</TableHead>
          <TableHead className="hidden @6xl:table-cell">{t("admin.joined")}</TableHead>
          <TableHead className="hidden @[50rem]:table-cell">{t("admin.lastSignIn")}</TableHead>
          <TableHead>
            <span className="sr-only">{t("admin.actionsColumn")}</span>
          </TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {users.map((u) => (
          <TableRow key={u.id}>
            <TableCell className="max-w-0">
              <button
                type="button"
                title={u.name}
                className="flex max-w-full items-center gap-2.5 rounded-md text-left font-medium outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring/50"
                onClick={() => onOpen(u)}
              >
                <PersonAvatar person={u} src={picture?.(u)} aria-hidden className="size-7 shrink-0" />
                <span className="truncate">{u.name}</span>
              </button>
            </TableCell>
            <TableCell className="hidden max-w-0 truncate text-muted-foreground @[50rem]:table-cell" title={u.email}>
              {u.email || t("admin.noEmail")}
            </TableCell>
            <TableCell>{isAdmin(u) ? <Badge>{t("admin.admin")}</Badge> : <span className="text-muted-foreground">{t("admin.member")}</span>}</TableCell>
            <TableCell>
              <MFABadge user={u} />
            </TableCell>
            <TableCell>
              <Status user={u} />
            </TableCell>
            <TableCell className="hidden text-muted-foreground @6xl:table-cell">{format.date(u.createdAt)}</TableCell>
            <TableCell className="hidden text-muted-foreground @[50rem]:table-cell">{u.lastSignInAt ? format.relative(u.lastSignInAt) : t("admin.never")}</TableCell>
            <TableCell className="text-right">
              <PersonActions user={u} meID={meID} onAction={onAction} />
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

/** What goes under someone's name: their email, unless it is what stands for the name (Members). */
export function EmailLine({ user: u }: { user: Account }) {
  const { t } = useT();
  return u.email && u.email === u.name ? t("admin.noName") : u.email || t("admin.noEmail");
}

/** The people as rows, where the table has no room: the row opens the details, the menu the actions. */
export function PeopleRows({ users, meID, onOpen, onAction }: ListProps) {
  const { t } = useT();
  const { picture } = useAccounts();
  return (
    <ul aria-label={t("admin.users")} className="divide-y @[38rem]:hidden">
      {users.map((u) => (
        <li key={u.id} className="flex items-center gap-2 py-2.5 first:pt-0 last:pb-0">
          <button type="button" aria-label={u.name} className="min-w-0 flex-1 rounded-md text-left outline-none focus-visible:ring-3 focus-visible:ring-ring/50" onClick={() => onOpen(u)}>
            <PersonRow
              person={u}
              src={picture?.(u)}
              meta={
                <span className="flex flex-col gap-1">
                  <span className="truncate"><EmailLine user={u} /></span>
                  <span className="flex flex-wrap gap-1">
                    {isAdmin(u) && <Badge>{t("admin.admin")}</Badge>}
                    <MFABadge user={u} quiet />
                    {u.pending && !isBanned(u) && <Badge variant="warning">{t("admin.pending")}</Badge>}
                    {u.bannedAt && <Badge variant="destructive">{t("admin.banned")}</Badge>}
                    <ProviderBan user={u} />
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

/** Where a home account's second factor is: at the provider. Else green with one; amber for an admin without one, who
 * can't open the admin pages. quiet: only what matters on a phone, so nothing for a home account or a member without
 * one. full: the provider's whole name. */
export function MFABadge({ user, quiet, full }: { user: Account; quiet?: boolean; full?: boolean }) {
  const { t } = useT();
  const { home } = useAccounts();
  if (user.atProvider) return quiet ? null : <ProviderBadge variant="secondary" full={full} text={t("admin.mfaAtProvider", { name: home?.name ?? t("admin.mfaProvider") })} />;
  if (user.mfa) return <Badge variant="success">{t("admin.mfaOn")}</Badge>;
  if (isAdmin(user)) return <Badge variant="warning">{t("admin.mfaMissing")}</Badge>;
  return quiet ? null : <span className="text-muted-foreground">{t("admin.mfaOff")}</span>;
}

/** The home provider's ban, which only it lifts: apart from this app's own. */
function ProviderBan({ user, full }: { user: Account; full?: boolean }) {
  const { t } = useT();
  const { home } = useAccounts();
  return user.bannedAtProvider ? <ProviderBadge variant="destructive" full={full} text={t("admin.bannedAtProvider", { name: home?.name ?? t("admin.mfaProvider") })} /> : null;
}

/** A badge naming the provider, which may be a long host: cut in the list, whole over several lines when full. */
function ProviderBadge({ variant, text, full }: { variant: "secondary" | "destructive"; text: string; full?: boolean }) {
  if (full) return <Badge variant={variant} className="h-auto max-w-full shrink whitespace-normal wrap-anywhere">{text}</Badge>;
  return (
    <Badge variant={variant} className="max-w-32" title={text}>
      <span className="truncate">{text}</span>
    </Badge>
  );
}

export function Status({ user, full }: { user: Account; full?: boolean }) {
  const { t } = useT();
  if (user.pending && !isBanned(user)) return <Badge variant="warning">{t("admin.pending")}</Badge>;
  if (!isBanned(user)) return <span className="text-muted-foreground">{t("admin.active")}</span>;
  return (
    <span className="flex flex-col items-start gap-0.5">
      {user.bannedAt && <Badge variant="destructive">{t("admin.banned")}</Badge>}
      {user.bannedAt && user.banReason && (
        <span className={`text-xs text-muted-foreground ${full ? "wrap-anywhere" : "max-w-32 truncate"}`} title={full ? undefined : user.banReason}>
          {t("admin.banReasonShown", { reason: user.banReason })}
        </span>
      )}
      <ProviderBan user={user} full={full} />
    </span>
  );
}

/** The menu of what an admin may do to someone; "You" on their own row. */
function PersonActions({ user: u, meID, onAction }: { user: Account; meID: string; onAction: (u: Account, a: Action) => void }) {
  const { t } = useT();
  const { passwordsOff, localOff } = useAuthState().data ?? {};
  // How a home account signs in and whether it is admin are the provider's: the server refuses those here. The rest
  // applies to this app alone, and says so.
  const home = u.atProvider;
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
        {/* Local login off, the server serves neither link: the home provider is the only way in. */}
        {!u.bannedAt && !isAdmin(u) && !localOff && !home && (
          <DropdownMenuItem onSelect={pick("link")}>{passwordsOff ? t("admin.passkeyLink") : t("admin.passwordLink")}</DropdownMenuItem>
        )}
        {/* Someone who never signed in has no email, session or group yet: the server refuses them. */}
        {!u.bannedAt && !localOff && !home && u.email && <DropdownMenuItem onSelect={pick("recover")}>{t("admin.recoveryLink")}</DropdownMenuItem>}
        {!home && isAdmin(u) && <DropdownMenuItem onSelect={pick("revoke")}>{t("admin.revoke")}</DropdownMenuItem>}
        {!home && !isAdmin(u) && !u.bannedAt && u.email && <DropdownMenuItem onSelect={pick("grant")}>{t("admin.grant")}</DropdownMenuItem>}
        {u.email && <DropdownMenuItem onSelect={pick("sessions")}>{t("admin.sessions")}</DropdownMenuItem>}
        {u.bannedAt ? (
          <DropdownMenuItem onSelect={pick("unban")}>{t("admin.unban")}</DropdownMenuItem>
        ) : (
          !isAdmin(u) && (
            <DropdownMenuItem variant="destructive" onSelect={pick("ban")}>
              {home ? t("admin.banHome") : t("admin.ban")}
            </DropdownMenuItem>
          )
        )}
        <DropdownMenuItem variant="destructive" onSelect={pick("delete")}>
          {home ? t("admin.removeUser") : t("admin.deleteUser")}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
