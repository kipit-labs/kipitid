import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Search, TriangleAlert, UserPlus } from "lucide-react";
import { useMemo, useState, type ReactNode } from "react";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { Input } from "@kipit-labs/kipitidy/input";

import { useAccounts } from "../context.js";
import { useErrorToast } from "../errors.js";
import { ListState } from "../list-state.js";
import { Page } from "../page.js";
import { adminsWithoutMFA, groupPeople, searchPeople } from "../people.js";
import { accountsKeys, useApi, useAuthState, useMe } from "../state.js";
import { useT } from "../t.js";
import type { Account } from "../types.gen.js";
import { InviteDialog, PendingInvites } from "./invites.js";
import { PeopleGroup, type Action } from "./people-list.js";
import { PersonSheet } from "./person-sheet.js";
import { BanDialog, Confirm, PasswordLinkDialog } from "./user-dialogs.js";
import { UserSessionsDialog } from "./user-sessions.js";

/** Every account, found by name or email, with what an admin may do to each (a password link, admin or not, a ban), and
 * the invites nobody used yet. details: what the app adds to someone's details. */
export function Members({ details }: { details?: (user: Account) => ReactNode }) {
  const { t } = useT();
  const api = useApi();
  const me = useMe();
  const qc = useQueryClient();
  const toastError = useErrorToast();
  const { localOff, adminMfaOptional } = useAuthState().data ?? {};
  const homeName = useAccounts().home?.name ?? t("admin.mfaProvider");
  const users = useQuery({ queryKey: accountsKeys.users, queryFn: () => api.users() });
  // Local login off, the server serves no invites.
  const invites = useQuery({ queryKey: accountsKeys.invites, queryFn: api.invites, enabled: !localOff });
  // Someone may have no name: every width, dialog and message then says their email.
  const people = useMemo(() => (users.data ?? []).map((u) => (u.name ? u : { ...u, name: u.email || t("admin.noEmail") })), [users.data, t]);
  const [search, setSearch] = useState("");
  const [inviting, setInviting] = useState(false);
  const [shown, setShown] = useState<Account | null>(null);
  const [pending, setPending] = useState<{ user: Account; action: Action } | null>(null);
  // As the list has them now: details may change them.
  const open = shown && (people.find((u) => u.id === shown.id) ?? shown);
  const list = useMemo(() => searchPeople(people, search), [people, search]);
  const { admins, members, banned } = groupPeople(list);
  const invited = searchPeople(invites.data ?? [], search);
  const noMFA = adminMfaOptional ? [] : adminsWithoutMFA(people);
  const close = () => setPending(null);
  const changed = (message: string) => {
    toast.success(message);
    close();
    void qc.invalidateQueries({ queryKey: accountsKeys.users });
    void qc.invalidateQueries({ queryKey: accountsKeys.audit });
  };
  const group = useMutation({
    meta: { error: false },
    onError: toastError(t("admin.saveFailed")),
    mutationFn: ({ user, member }: { user: Account; member: boolean }) => api.setGroup(user.id, "admin", member),
    onSuccess: (_, { user, member }) => changed(member ? t("admin.granted", { name: user.name }) : t("admin.revoked", { name: user.name })),
  });
  const unban = useMutation({
    meta: { error: false },
    onError: toastError(t("admin.saveFailed")),
    mutationFn: (user: Account) => api.unban(user.id),
    onSuccess: (_, user) => changed(user.bannedAtProvider ? t("admin.unbannedHere", { name: user.name, home: homeName }) : t("admin.unbanned", { name: user.name })),
  });
  const recover = useMutation({
    meta: { error: false },
    onError: toastError(t("admin.linkFailed")),
    mutationFn: (user: Account) => api.recoveryLink(user.id),
    onSuccess: (_, user) => changed(t("admin.linkSent", { email: user.email })),
  });
  const remove = useMutation({
    meta: { error: false },
    onError: toastError(t("admin.deleteFailed")),
    mutationFn: (user: Account) => api.deleteUser(user.id),
    onSuccess: (_, user) => changed(user.atProvider ? t("admin.userRemoved", { name: user.name }) : t("admin.userDeleted", { name: user.name })),
  });
  const name = pending?.user.name ?? "";
  const atHome = pending?.user.atProvider;
  const props = { meID: me.id, onOpen: setShown, onAction: (user: Account, action: Action) => setPending({ user, action }) };
  return (
    <Page
      title={t("admin.users")}
      description={t("admin.usersDescription")}
      actions={
        !localOff && (
          <Button onClick={() => setInviting(true)}>
            <UserPlus data-icon="inline-start" />
            {t("admin.inviteSomeone")}
          </Button>
        )
      }
    >
      {noMFA.length > 0 && (
        <p className="flex items-start gap-2 rounded-lg border border-warning/30 bg-warning/10 px-3 py-2.5 text-sm text-warning">
          <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
          {t("admin.noMFAWarning", { count: noMFA.length, names: noMFA.map((u) => u.name).join(", ") })}
        </p>
      )}
      <div className="flex flex-wrap items-center gap-3">
        <div className="relative min-w-0 flex-1 sm:max-w-xs">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
          <Input type="search" aria-label={t("admin.searchPeople")} placeholder={t("admin.searchPeople")} className="pl-8 text-ellipsis" value={search} onChange={(e) => setSearch(e.target.value)} />
        </div>
        {users.data && (
          <p role="status" className="ml-auto text-sm text-muted-foreground">
            {t("admin.peopleCount", { count: list.length })}
          </p>
        )}
      </div>
      <ListState query={users} />
      {users.data && !list.length && !invited.length && <p className="py-6 text-center text-sm text-muted-foreground">{t("admin.noMatch")}</p>}
      {/* First: they wait for something, and a new one shows without scrolling. One failure is said once. */}
      {!users.isError && <PendingInvites query={invites} shown={invited} people={people} />}
      <PeopleGroup title={t("admin.admins")} description={t("admin.adminsDescription")} users={admins} {...props} />
      <PeopleGroup title={t("admin.members")} users={members} {...props} />
      <PeopleGroup title={t("admin.bannedPeople")} users={banned} {...props} />
      {inviting && <InviteDialog onClose={() => setInviting(false)} />}
      <PersonSheet user={open} onClose={() => setShown(null)}>
        {open && details?.(open)}
      </PersonSheet>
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
        description={pending?.user.bannedAtProvider ? t("admin.unbanDescriptionHere", { home: homeName }) : atHome ? t("admin.unbanDescriptionHome") : t("admin.unbanDescription")}
        confirm={t("admin.unban")}
        pending={unban.isPending}
        onConfirm={() => pending && unban.mutate(pending.user)}
      />
      <Confirm
        open={pending?.action === "recover"}
        onClose={close}
        title={t("admin.recoveryTitle", { name })}
        description={t("admin.recoveryDescription")}
        confirm={t("admin.emailLink")}
        pending={recover.isPending}
        onConfirm={() => pending && recover.mutate(pending.user)}
      />
      <Confirm
        open={pending?.action === "delete"}
        onClose={close}
        title={atHome ? t("admin.removeUserTitle", { name }) : t("admin.deleteUserTitle", { name })}
        // An account the home provider signs in only leaves the app (the app's Repo.DeleteUser).
        description={atHome ? t("admin.deleteUserDescriptionHome", { home: homeName }) : t("admin.deleteUserDescription")}
        confirm={atHome ? t("admin.removeUser") : t("admin.deleteUser")}
        destructive
        pending={remove.isPending}
        onConfirm={() => pending && remove.mutate(pending.user)}
      />
      {pending?.action === "sessions" && <UserSessionsDialog user={pending.user} onClose={close} />}
      {pending?.action === "ban" && <BanDialog user={pending.user} onClose={close} onBanned={() => changed(atHome ? t("admin.bannedToastHome", { name }) : t("admin.bannedToast", { name }))} />}
      {pending?.action === "link" && <PasswordLinkDialog user={pending.user} onClose={close} />}
    </Page>
  );
}
