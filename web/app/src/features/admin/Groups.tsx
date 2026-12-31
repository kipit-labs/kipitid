import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Plus, UsersRound } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { CheckboxField } from "@kipit-labs/kipitidy/checkbox-field";
import { ConfirmDialog } from "@kipit-labs/kipitidy/confirm-dialog";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";
import { EmptyState } from "@kipit-labs/kipitidy/empty-state";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { PageHeader } from "@kipit-labs/kipitidy/page-header";
import { Section } from "@kipit-labs/kipitidy/section";
import { accountsKeys, ListState, useApi } from "@kipit-labs/accounts";

import { api, isAdmin, type SharedGroup } from "@/lib/api";
import { errorMessage } from "@/lib/errors";

export const sharedGroupsKey = ["admin", "shared-groups"];

/** The groups that belong to no app: any restricted app may let them in. */
export function AdminGroups() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [adding, setAdding] = useState(false);
  const [open, setOpen] = useState<string>();
  const groups = useQuery({ queryKey: sharedGroupsKey, queryFn: api.sharedGroups });
  const changed = () => Promise.all([qc.invalidateQueries({ queryKey: sharedGroupsKey }), qc.invalidateQueries({ queryKey: accountsKeys.groups }), qc.invalidateQueries({ queryKey: accountsKeys.users })]);
  const remove = useMutation({
    meta: { error: t("admin.saveFailed") },
    mutationFn: (g: SharedGroup) => api.removeSharedGroup(g.name),
    onSuccess: (_, g) => {
      toast.success(t("admin.groupDeleted", { name: g.name }));
      void changed();
    },
  });
  const addButton = (
    <Button onClick={() => setAdding(true)}>
      <Plus data-icon="inline-start" />
      {t("admin.addGroupOpen")}
    </Button>
  );
  return (
    <div className="space-y-6">
      <PageHeader title={t("admin.groups")} description={t("admin.groupsDescription")} actions={groups.data?.length ? addButton : undefined} />
      {groups.data?.length === 0 ? (
        <EmptyState icon={UsersRound} title={t("admin.noGroups")} description={t("admin.noGroupsHint")} action={addButton} />
      ) : (
        <Section>
          <ListState query={groups} rows={2} />
          {groups.data && (
            <ul aria-label={t("admin.groups")} className="divide-y">
              {groups.data.map((g) => (
                <li key={g.name} aria-label={g.name} className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3 first:pt-0 last:pb-0">
                  <div className="min-w-0 flex-1 basis-56">
                    <p className="text-sm font-medium">{g.name}</p>
                    <p className="text-xs text-muted-foreground">
                      {t("admin.groupMembers", { count: g.members })}&emsp;{g.apps.length ? t("admin.groupApps", { apps: g.apps.join(", ") }) : t("admin.groupNoApp")}
                    </p>
                  </div>
                  <div className="flex flex-wrap gap-2">
                    <Button size="sm" variant="outline" aria-label={t("admin.groupPeopleOf", { name: g.name })} onClick={() => setOpen(g.name)}>
                      {t("admin.groupPeople")}
                    </Button>
                    <ConfirmDialog
                      trigger={
                        <Button size="sm" variant="destructive" aria-label={t("admin.deleteGroupOf", { name: g.name })}>
                          {t("admin.deleteGroup")}
                        </Button>
                      }
                      title={t("admin.deleteGroupTitle", { name: g.name })}
                      description={t("admin.deleteGroupDescription")}
                      confirmLabel={t("admin.deleteGroup")}
                      cancelLabel={t("common.cancel")}
                      onConfirm={() => remove.mutate(g)}
                    />
                  </div>
                </li>
              ))}
            </ul>
          )}
        </Section>
      )}
      <Dialog open={adding} onOpenChange={setAdding}>
        <DialogContent>
          <AddGroup
            onAdded={(name) => {
              setAdding(false);
              void changed();
              setOpen(name);
            }}
          />
        </DialogContent>
      </Dialog>
      <Dialog open={!!open} onOpenChange={(o) => !o && setOpen(undefined)}>
        <DialogContent>{open && <People group={open} onChanged={changed} />}</DialogContent>
      </Dialog>
    </div>
  );
}

function AddGroup({ onAdded }: { onAdded: (name: string) => void }) {
  const { t } = useTranslation();
  const [name, setName] = useState("");
  const add = useMutation({ meta: { error: false }, mutationFn: () => api.addSharedGroup(name.trim()), onSuccess: () => onAdded(name.trim()) });
  return (
    <form
      className="contents"
      onSubmit={(e) => {
        e.preventDefault();
        add.mutate();
      }}
    >
      <DialogHeader>
        <DialogTitle>{t("admin.addGroupOpen")}</DialogTitle>
        <DialogDescription>{t("admin.addGroupDescription")}</DialogDescription>
      </DialogHeader>
      <FloatingInput
        label={t("admin.groupName")}
        description={t("admin.groupNameHint")}
        required
        autoFocus
        autoComplete="off"
        autoCapitalize="none"
        spellCheck={false}
        value={name}
        onChange={(e) => setName(e.target.value.toLowerCase())}
      />
      {add.isError && (
        <p role="alert" className="text-sm text-destructive">
          {errorMessage(add.error)}
        </p>
      )}
      <DialogFooter>
        <Button type="submit" loading={add.isPending}>
          {t("admin.addGroup")}
        </Button>
      </DialogFooter>
    </form>
  );
}

/** Who is in a group, a checkbox each: ticking one puts them in at once. Admins get in every app without it. */
function People({ group, onChanged }: { group: string; onChanged: () => Promise<unknown> }) {
  const { t } = useTranslation();
  const accounts = useApi();
  const users = useQuery({ queryKey: accountsKeys.users, queryFn: () => accounts.users() });
  const qc = useQueryClient();
  const set = useMutation({
    meta: { error: t("admin.saveFailed") },
    // Ticked at once, whoever else is being saved; onChanged reads the real list again, after a failure too.
    onMutate: async ({ id, member }: { id: string; member: boolean }) => {
      await qc.cancelQueries({ queryKey: accountsKeys.users });
      qc.setQueryData(accountsKeys.users, (us: typeof users.data) =>
        us?.map((u) => (u.id === id ? { ...u, groups: member ? [...u.groups, group] : u.groups.filter((g) => g !== group) } : u)),
      );
    },
    mutationFn: ({ id, member }: { id: string; member: boolean }) => accounts.setGroup(id, group, member),
    onSettled: onChanged,
  });
  const people = users.data?.filter((u) => !isAdmin(u) && (!u.bannedAt || u.groups.includes(group)));
  return (
    <>
      <DialogHeader>
        <DialogTitle>{t("admin.groupPeopleTitle", { name: group })}</DialogTitle>
        <DialogDescription>{t("admin.groupPeopleDescription")}</DialogDescription>
      </DialogHeader>
      <ListState query={users} rows={3} />
      {people?.length === 0 && <p className="text-sm text-muted-foreground">{t("admin.groupNobody")}</p>}
      <div className="max-h-[60vh] space-y-3 overflow-y-auto">
        {people?.map((u) => (
          <CheckboxField
            key={u.id}
            label={u.name || u.email}
            description={u.name && u.email}
            checked={u.groups.includes(group)}
            onCheckedChange={(member) => set.mutate({ id: u.id, member })}
          />
        ))}
      </div>
    </>
  );
}
