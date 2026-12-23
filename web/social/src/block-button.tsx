import { Ban } from "lucide-react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { ConfirmDialog } from "@kipit-labs/kipitidy/confirm-dialog";

import { useNamed, useSocial } from "./context.js";
import { useErrorMessage } from "./errors.js";
import { useBlock, useUnblock } from "./hooks.js";
import type { Person, Relation } from "./types.gen.js";

export type BlockButtonProps = {
  person: Person;
  /** How the viewer relates to person: "blocked" offers to unblock. */
  relation: Relation;
  size?: "sm" | "default";
};

/** Blocks person once confirmed, or unblocks them. Nothing for the viewer themselves, or signed out. */
export function BlockButton({ person, relation, size = "sm" }: BlockButtonProps) {
  const { t } = useTranslation("social");
  const { viewerId } = useSocial();
  const errorMessage = useErrorMessage();
  const { name } = useNamed()(person);
  const block = useBlock();
  const unblock = useUnblock();
  if (viewerId === undefined || relation === "self") return null;
  const onError = (err: unknown) => toast.error(errorMessage(err, t("blocks.failed")));
  if (relation === "blocked")
    return (
      <Button
        size={size}
        variant="outline"
        loading={unblock.isPending}
        onClick={() => unblock.mutate(person.id, { onSuccess: () => toast.success(t("blocks.unblocked", { name })), onError })}
      >
        {t("blocks.unblock")}
      </Button>
    );
  return (
    <ConfirmDialog
      trigger={
        <Button size={size} variant="outline" loading={block.isPending}>
          <Ban data-icon="inline-start" />
          {t("blocks.block")}
        </Button>
      }
      title={t("blocks.title", { name })}
      description={t("blocks.description")}
      confirmLabel={t("blocks.block")}
      cancelLabel={t("blocks.cancel")}
      destructive
      onConfirm={() => block.mutate(person.id, { onSuccess: () => toast.success(t("blocks.done", { name })), onError })}
    />
  );
}
