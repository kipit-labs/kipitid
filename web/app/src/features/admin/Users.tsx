import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Ellipsis } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@kipit-labs/kipitidy/dropdown-menu";
import { Loading } from "@kipit-labs/kipitidy/loading";
import { PersonRow } from "@kipit-labs/kipitidy/person-row";
import { Section } from "@kipit-labs/kipitidy/section";

import { api, isAdmin, type User } from "@/lib/api";
import { useMe } from "@/lib/auth";

import { BanDialog, Confirm, PasswordLinkDialog } from "./UserDialogs";

const usersKey = ["admin", "users"];

/** What an admin is about to do to someone, in a dialog. */
type Pending = { user: User; action: "ban" | "unban" | "grant" | "revoke" | "link" };

/** Every account, with what an admin may do to each: a password link, admin or not, a ban. */
export function AdminUsers() {
  const { t } = useTranslation();
  const me = useMe();
  const qc = useQueryClient();
  const users = useQuery({ queryKey: usersKey, queryFn: api.users });
  const [pending, setPending] = useState<Pending | null>(null);
  const close = () => setPending(null);
  const changed = (message: string) => {
    toast.success(message);
    close();
    void qc.invalidateQueries({ queryKey: usersKey });
    void qc.invalidateQueries({ queryKey: ["admin", "audit"] });
  };
  const group = useMutation({
    meta: { error: t("admin.saveFailed") },
    mutationFn: ({ user, member }: { user: User; member: boolean }) => api.setGroup(user.id, "admin", member),
    onSuccess: (_, { user, member }) => changed(t(member ? "admin.granted" : "admin.revoked", { name: user.name })),
  });
  const unban = useMutation({
    meta: { error: t("admin.saveFailed") },
    mutationFn: (user: User) => api.unban(user.id),
    onSuccess: (_, user) => changed(t("admin.unbanned", { name: user.name })),
  });
  const name = pending?.user.name ?? "";
  return (
    <Section title={t("admin.users")} description={t("admin.usersDescription")}>
      {users.isPending ? (
        <Loading className="py-4" />
      ) : (
        <ul aria-label={t("admin.users")} className="divide-y">
          {users.data?.map((u) => (
            <li key={u.id} className="py-2 first:pt-0 last:pb-0">
              <PersonRow
                person={u}
                meta={
                  <>
                    {u.email}
                    {isAdmin(u) && <Badge>{t("admin.admin")}</Badge>}
                    {u.mfa && <Badge>{t("admin.mfa")}</Badge>}
                    {u.bannedAt && <Badge danger>{t("admin.banned")}</Badge>}
                  </>
                }
                action={
                  u.id === me.id ? (
                    <span className="text-xs text-muted-foreground">{t("admin.you")}</span>
                  ) : (
                    <DropdownMenu>
                      <DropdownMenuTrigger asChild>
                        <Button size="icon-sm" variant="ghost" aria-label={t("admin.actions", { name: u.name })}>
                          <Ellipsis />
                        </Button>
                      </DropdownMenuTrigger>
                      <DropdownMenuContent align="end">
                        {!u.bannedAt && !isAdmin(u) && (
                          <DropdownMenuItem onSelect={() => setPending({ user: u, action: "link" })}>{t("admin.passwordLink")}</DropdownMenuItem>
                        )}
                        {isAdmin(u) ? (
                          <DropdownMenuItem onSelect={() => setPending({ user: u, action: "revoke" })}>{t("admin.revoke")}</DropdownMenuItem>
                        ) : (
                          !u.bannedAt && <DropdownMenuItem onSelect={() => setPending({ user: u, action: "grant" })}>{t("admin.grant")}</DropdownMenuItem>
                        )}
                        {u.bannedAt ? (
                          <DropdownMenuItem onSelect={() => setPending({ user: u, action: "unban" })}>{t("admin.unban")}</DropdownMenuItem>
                        ) : (
                          !isAdmin(u) && (
                            <DropdownMenuItem variant="destructive" onSelect={() => setPending({ user: u, action: "ban" })}>
                              {t("admin.ban")}
                            </DropdownMenuItem>
                          )
                        )}
                      </DropdownMenuContent>
                    </DropdownMenu>
                  )
                }
              />
              {u.bannedAt && u.banReason && <p className="mt-1 pl-11 text-xs text-muted-foreground">{t("admin.banReasonShown", { reason: u.banReason })}</p>}
            </li>
          ))}
        </ul>
      )}
      <Confirm
        open={pending?.action === "grant"}
        onClose={close}
        title={t("admin.grantTitle", { name })}
        description={t("admin.grantDescription")}
        confirm={t("admin.grant")}
        pending={group.isPending}
        onConfirm={() => pending && group.mutate({ user: pending.user, member: true })}
      />
      <Confirm
        open={pending?.action === "revoke"}
        onClose={close}
        title={t("admin.revokeTitle", { name })}
        description={t("admin.revokeDescription")}
        confirm={t("admin.revoke")}
        pending={group.isPending}
        onConfirm={() => pending && group.mutate({ user: pending.user, member: false })}
      />
      <Confirm
        open={pending?.action === "unban"}
        onClose={close}
        title={t("admin.unbanTitle", { name })}
        description={t("admin.unbanDescription")}
        confirm={t("admin.unban")}
        pending={unban.isPending}
        onConfirm={() => pending && unban.mutate(pending.user)}
      />
      {pending?.action === "ban" && <BanDialog user={pending.user} onClose={close} onBanned={() => changed(t("admin.bannedToast", { name }))} />}
      {pending?.action === "link" && <PasswordLinkDialog user={pending.user} onClose={close} />}
    </Section>
  );
}

function Badge({ children, danger }: { children: React.ReactNode; danger?: boolean }) {
  return (
    <span className={`ml-2 rounded-full px-2 py-0.5 text-xs font-medium ${danger ? "bg-destructive/10 text-destructive" : "bg-primary/10 text-primary"}`}>
      {children}
    </span>
  );
}
