import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { DialogDescription, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";
import { Segmented, SegmentedItem } from "@kipit-labs/kipitidy/segmented";

import { api, type AdminApp, type CallAccess } from "@/lib/api";

/** What a kipit app may do in the others, as the people signed in to it. Each choice is saved as it is made. */
export function AppCalls({ app, others, listKey }: { app: AdminApp; others: AdminApp[]; listKey: string[] }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const save = useMutation({
    meta: { error: t("admin.saveFailed") },
    mutationFn: ({ other, access }: { other: AdminApp; access: CallAccess }) => api.setClientCall(app.id, other.id, access),
    onSuccess: (_, { other }) => {
      toast.success(t("admin.callSaved", { name: app.name, app: other.name }));
      return qc.invalidateQueries({ queryKey: listKey });
    },
  });
  const accessOf = (other: AdminApp): CallAccess => {
    const call = app.calls.find((c) => c.app === other.id);
    return !call ? "none" : call.full ? "full" : call.write ? "write" : "read";
  };
  return (
    <>
      <DialogHeader>
        <DialogTitle>{t("admin.callsTitle", { name: app.name })}</DialogTitle>
        <DialogDescription>{t("admin.callsDescription", { name: app.name })}</DialogDescription>
      </DialogHeader>
      <ul className="divide-y">
        {others.map((other) => (
          <li key={other.id} className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 py-3">
            <span className="text-sm font-medium">{other.name}</span>
            <div role="group" aria-label={t("admin.callOf", { name: app.name, app: other.name })}>
              <Segmented value={accessOf(other)} disabled={save.isPending} onValueChange={(v) => save.mutate({ other, access: v as CallAccess })}>
                <SegmentedItem value="none">{t("admin.callNone")}</SegmentedItem>
                <SegmentedItem value="read">{t("admin.callRead")}</SegmentedItem>
                <SegmentedItem value="write">{t("admin.callWrite")}</SegmentedItem>
                <SegmentedItem value="full">{t("admin.callFull")}</SegmentedItem>
              </Segmented>
            </div>
          </li>
        ))}
      </ul>
      <p className="text-xs text-muted-foreground">{t("admin.callFullHint")}</p>
    </>
  );
}
