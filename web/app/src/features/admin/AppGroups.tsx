import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { CheckboxField } from "@kipit-labs/kipitidy/checkbox-field";

import { api, type User } from "@/lib/api";
import { useMe } from "@/lib/auth";

/** The groups of the apps (`<client>:<name>`) someone is in, a checkbox each: ticking one puts them in at once. Those
 * an app no longer declares show while the person is still in them, to take them out. Nothing when no app has any. */
export function AppGroups({ user }: { user: User }) {
  const { t } = useTranslation();
  const me = useMe();
  const qc = useQueryClient();
  const groups = useQuery({ queryKey: ["admin", "groups"], queryFn: api.groups });
  const [mine, setMine] = useState(user.groups);
  const set = useMutation({
    meta: { error: t("admin.saveFailed") },
    mutationFn: ({ group, member }: { group: string; member: boolean }) => api.setGroup(user.id, group, member),
    onMutate: ({ group, member }) => setMine((gs) => toggle(gs, group, member)),
    onError: (_, { group, member }) => setMine((gs) => toggle(gs, group, !member)),
    onSuccess: (_, { group, member }) => {
      toast.success(t(member ? "admin.groupAdded" : "admin.groupRemoved", { name: user.name, group }));
      void qc.invalidateQueries({ queryKey: ["admin", "users"] });
      void qc.invalidateQueries({ queryKey: ["admin", "audit"] });
    },
  });
  const app = (g: string) => g.includes(":");
  const shown = [...new Set([...(groups.data ?? []).filter(app), ...mine.filter(app)])];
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
