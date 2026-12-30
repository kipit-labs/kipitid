import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { MailPlus, ScrollText, Search, TriangleAlert } from "lucide-react";
import { useMemo, useState, type ReactNode } from "react";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { Input } from "@kipit-labs/kipitidy/input";
import { Section } from "@kipit-labs/kipitidy/section";
import { Segmented, SegmentedItem } from "@kipit-labs/kipitidy/segmented";

import { useAccounts, useLink, usePaths } from "../context.js";
import { useErrorToast } from "../errors.js";
import { ListState } from "../list-state.js";
import { Page } from "../page.js";
import { adminsWithoutMFA, filterPeople, type PeopleFilter } from "../people.js";
import { accountsKeys, useApi, useAuthState, useMe } from "../state.js";
import { useT } from "../t.js";
import type { Account } from "../types.gen.js";
import { PeopleRows, PeopleTable, type Action } from "./people-list.js";
import { PersonSheet } from "./person-sheet.js";
import { BanDialog, Confirm, PasswordLinkDialog } from "./user-dialogs.js";
import { UserSessionsDialog } from "./user-sessions.js";

/** Every account, found by name or email, with what an admin may do to each: a password link, admin or not, a ban.
 * details: what the app adds to someone's details. */
export function Members({ details }: { details?: (user: Account) => ReactNode }) {
  const { t } = useT();
  const api = useApi();
  const me = useMe();
  const qc = useQueryClient();
  const toastError = useErrorToast();
  const { invites, audit } = usePaths();
  const invitesLink = useLink(invites);
  const auditLink = useLink(audit?.() ?? "");
  const { localOff, adminMfaOptional } = useAuthState().data ?? {};
  const homeName = useAccounts().home?.name ?? t("admin.mfaProvider");
  const users = useQuery({ queryKey: accountsKeys.users, queryFn: () => api.users() });
  // Someone may have no name: every width, dialog and message then says their email.
  const people = useMemo(() => (users.data ?? []).map((u) => (u.name ? u : { ...u, name: u.email || t("admin.noEmail") })), [users.data, t]);
  const [search, setSearch] = useState("");
  const [filter, setFilter] = useState<PeopleFilter>("all");
  const [shown, setShown] = useState<Account | null>(null);
  const [pending, setPending] = useState<{ user: Account; action: Action } | null>(null);
  // As the list has them now: details may change them.
  const open = shown && (people.find((u) => u.id === shown.id) ?? shown);
  const list = useMemo(() => filterPeople(people, search, filter), [people, search, filter]);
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
  const props = { users: list, meID: me.id, onOpen: setShown, onAction: (user: Account, action: Action) => setPending({ user, action }) };
  return (
    <Page
      title={t("admin.users")}
      description={t("admin.usersDescription")}
      actions={
        <>
          {audit && (
            <Button variant="outline" asChild>
              <a {...auditLink}>
                <ScrollText data-icon="inline-start" />
                {t("audit.title")}
              </a>
            </Button>
          )}
          {/* Local login off, the server serves no invites. */}
          {!localOff && (
            <Button asChild>
              <a {...invitesLink}>
                <MailPlus data-icon="inline-start" />
                {t("admin.inviteSomeone")}
              </a>
            </Button>
          )}
        </>
      }
    >
      {noMFA.length > 0 && (
        <p className="flex items-start gap-2 rounded-lg border border-warning/30 bg-warning/10 px-3 py-2.5 text-sm text-warning">
          <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
          {t("admin.noMFAWarning", { count: noMFA.length, names: noMFA.map((u) => u.name).join(", ") })}
        </p>
      )}
      <Section>
        <div className="flex flex-col gap-3 sm:flex-row sm:items-center">
          <div className="relative sm:max-w-xs sm:flex-1">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
            <Input type="search" aria-label={t("admin.searchPeople")} placeholder={t("admin.searchPeople")} className="pl-8 text-ellipsis" value={search} onChange={(e) => setSearch(e.target.value)} />
          </div>
          <Segmented aria-label={t("admin.show")} value={filter} onValueChange={(v) => setFilter(v as PeopleFilter)}>
            <SegmentedItem value="all">{t("admin.filterAll")}</SegmentedItem>
            <SegmentedItem value="admins">{t("admin.filterAdmins")}</SegmentedItem>
            <SegmentedItem value="banned">{t("admin.filterBanned")}</SegmentedItem>
          </Segmented>
          {users.data && (
            <p role="status" className="text-sm text-muted-foreground sm:ml-auto">
              {t("admin.peopleCount", { count: list.length })}
            </p>
          )}
        </div>
        <ListState query={users} />
        {users.data &&
          (list.length ? (
            <div className="@container">
              <PeopleTable {...props} />
              <PeopleRows {...props} />
            </div>
          ) : (
            <p className="py-6 text-center text-sm text-muted-foreground">{t("admin.noMatch")}</p>
          ))}
      </Section>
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
