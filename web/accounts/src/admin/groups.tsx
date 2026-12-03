import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";
import { CheckboxField } from "@kipit-labs/kipitidy/checkbox-field";

import { useErrorToast } from "../errors.js";
import { accountsKeys, useApi, useMe } from "../state.js";
import { useT } from "../t.js";
import type { Account } from "../types.gen.js";

/** The groups besides admin someone is in, a checkbox each: ticking one puts them in at once. Those the app no longer
 * declares show while the person is still in them, to take them out. Nothing when there are none. */
export function Groups({ user }: { user: Account }) {
  const { t } = useT();
  const api = useApi();
  const me = useMe();
  const qc = useQueryClient();
  const toastError = useErrorToast();
  const groups = useQuery({ queryKey: accountsKeys.groups, queryFn: api.groups });
  const [mine, setMine] = useState(user.groups);
  const set = useMutation({
    meta: { error: false },
    mutationFn: ({ group, member }: { group: string; member: boolean }) => api.setGroup(user.id, group, member),
    onMutate: ({ group, member }) => setMine((gs) => toggle(gs, group, member)),
    onError: (err, { group, member }) => {
      setMine((gs) => toggle(gs, group, !member));
      toastError(t("admin.saveFailed"))(err);
    },
    onSuccess: (_, { group, member }) => {
      toast.success(member ? t("admin.groupAdded", { name: user.name, group }) : t("admin.groupRemoved", { name: user.name, group }));
      void qc.invalidateQueries({ queryKey: accountsKeys.users });
      void qc.invalidateQueries({ queryKey: accountsKeys.audit });
    },
  });
  const other = (g: string) => g !== "admin";
  const shown = [...new Set([...(groups.data ?? []).filter(other), ...mine.filter(other)])];
  // An admin's own groups are another admin's to change.
  if (!shown.length || user.id === me.id) return null;
  return (
    <fieldset className="space-y-3 px-4">
      <legend className="mb-3 text-sm text-muted-foreground">{t("admin.appGroups")}</legend>
      {shown.map((g) => (
        <CheckboxField key={g} label={g} checked={mine.includes(g)} onCheckedChange={(member) => set.mutate({ group: g, member })} />
      ))}
    </fieldset>
  );
}

const toggle = (groups: string[], group: string, member: boolean) => (member ? [...groups, group] : groups.filter((g) => g !== group));
