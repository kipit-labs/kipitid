import { Ban, Ellipsis, UserMinus } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@kipit-labs/kipitidy/dropdown-menu";

import { ConfirmBlock, ConfirmUnfriend } from "./confirm.js";
import { useNamed, useSocial } from "./context.js";
import { useErrorMessage } from "./errors.js";
import { useBlock, useRemoveFriend } from "./hooks.js";
import type { Person, Relation } from "./types.gen.js";

/** What is rarely done to person, behind "⋯": unfriend and block, each confirmed. Nothing for oneself, someone blocked,
 * or signed out. */
export function PersonMenu({ person, relation }: { person: Person; relation: Relation }) {
  const { t } = useTranslation("social");
  const { viewerId } = useSocial();
  const errorMessage = useErrorMessage();
  const { name } = useNamed()(person);
  const remove = useRemoveFriend();
  const block = useBlock();
  const [open, setOpen] = useState(false);
  if (viewerId === undefined || relation === "self" || relation === "blocked") return null;
  const unfriend = () => {
    setOpen(false);
    remove.mutate(person.id, {
      onSuccess: () => toast.success(t("friends.removed")),
      onError: (err) => toast.error(errorMessage(err, t("friends.failed"))),
    });
  };
  const blockThem = () => {
    setOpen(false);
    block.mutate(person.id, {
      onSuccess: () => toast.success(t("blocks.done", { name })),
      onError: (err) => toast.error(errorMessage(err, t("blocks.failed"))),
    });
  };
  // The menu stays open under a dialog, which is inside it: selecting must not close it.
  const keepOpen = (e: Event) => e.preventDefault();
  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size="icon" aria-label={t("person.actions", { name })} loading={remove.isPending || block.isPending}>
          <Ellipsis />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {relation === "friends" && (
          <ConfirmUnfriend
            person={person}
            onConfirm={unfriend}
            trigger={
              <DropdownMenuItem onSelect={keepOpen}>
                <UserMinus aria-hidden />
                {t("friends.unfriend")}
              </DropdownMenuItem>
            }
          />
        )}
        <ConfirmBlock
          person={person}
          onConfirm={blockThem}
          trigger={
            <DropdownMenuItem variant="destructive" onSelect={keepOpen}>
              <Ban aria-hidden />
              {t("blocks.block")}
            </DropdownMenuItem>
          }
        />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
