import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ImageOff } from "lucide-react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { accountsKeys, Members } from "@kipit-labs/accounts";
import { Button } from "@kipit-labs/kipitidy/button";
import { ConfirmDialog } from "@kipit-labs/kipitidy/confirm-dialog";

import { api, type User } from "@/lib/api";

/** Everyone, from the accounts package: kipitid adds removing someone's picture. */
export function AdminUsers() {
  return <Members details={(u) => (u as User).picture && <RemovePicture user={u as User} />} />;
}

function RemovePicture({ user }: { user: User }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const remove = useMutation({
    meta: { error: t("admin.saveFailed") },
    mutationFn: () => api.removePictureOf(user.id),
    onSuccess: () => toast.success(t("admin.pictureRemoved", { name: user.name })),
    // After a failure too: they may have changed or removed it themselves.
    onSettled: () => Promise.all([qc.invalidateQueries({ queryKey: accountsKeys.users }), qc.invalidateQueries({ queryKey: accountsKeys.audit })]),
  });
  return (
    <div className="px-4">
      <ConfirmDialog
        trigger={
          <Button size="sm" variant="destructive" loading={remove.isPending}>
            <ImageOff data-icon="inline-start" />
            {t("admin.pictureRemove")}
          </Button>
        }
        title={t("admin.pictureRemoveTitle", { name: user.name })}
        description={t("admin.pictureRemoveDescription")}
        confirmLabel={t("admin.pictureRemove")}
        cancelLabel={t("common.cancel")}
        onConfirm={() => remove.mutate()}
      />
    </div>
  );
}
