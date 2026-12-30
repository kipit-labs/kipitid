import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { ConfirmDialog } from "@kipit-labs/kipitidy/confirm-dialog";

import { useNamed } from "./context.js";
import type { Person } from "./types.gen.js";

export type ConfirmProps = { person: Person; trigger: ReactNode; onConfirm: () => void };

/** Asks before unfriending person. */
export function ConfirmUnfriend({ person, trigger, onConfirm }: ConfirmProps) {
  const { t } = useTranslation("social");
  const { name } = useNamed()(person);
  return (
    <ConfirmDialog
      trigger={trigger}
      title={t("friends.unfriendTitle", { name })}
      description={t("friends.unfriendDescription")}
      confirmLabel={t("friends.unfriend")}
      cancelLabel={t("friends.keep")}
      destructive
      onConfirm={onConfirm}
    />
  );
}

/** Asks before blocking person, saying what it does and what stays public. */
export function ConfirmBlock({ person, trigger, onConfirm }: ConfirmProps) {
  const { t } = useTranslation("social");
  const { name } = useNamed()(person);
  return (
    <ConfirmDialog
      trigger={trigger}
      title={t("blocks.title", { name })}
      description={t("blocks.description")}
      confirmLabel={t("blocks.block")}
      cancelLabel={t("blocks.cancel")}
      destructive
      onConfirm={onConfirm}
    />
  );
}
