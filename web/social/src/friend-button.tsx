import { Check, UserMinus, UserPlus, X } from "lucide-react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";

import { ConfirmUnfriend } from "./confirm.js";
import { useLink, useSocial } from "./context.js";
import { useErrorMessage } from "./errors.js";
import { useAddFriend, useRemoveFriend } from "./hooks.js";
import type { Person, Relation } from "./types.gen.js";

export type FriendButtonProps = {
  person: Person;
  /** How the viewer relates to person. */
  relation: Relation;
  size?: "sm" | "default";
};

/** The friendship action that fits the relation: add, accept or decline, cancel, or unfriend (confirmed). */
export function FriendButton({ person, relation, size = "sm" }: FriendButtonProps) {
  const { t } = useTranslation("social");
  const { viewerId, signInHref, appName } = useSocial();
  const errorMessage = useErrorMessage();
  const add = useAddFriend();
  const remove = useRemoveFriend();
  const signIn = useLink(signInHref ?? "");
  const onError = (err: unknown) => toast.error(errorMessage(err, t("friends.failed")));
  const sendOrAccept = () =>
    add.mutate(person.id, {
      onSuccess: (rel) => toast.success(rel === "friends" ? t("friends.nowFriends") : t("friends.requestSent")),
      onError,
    });
  const drop = (done: string) => remove.mutate(person.id, { onSuccess: () => toast.success(done), onError });

  if (viewerId === undefined) {
    if (!signInHref) return null;
    return (
      <Button size={size} asChild>
        <a {...signIn}>{t("friends.signIn", { app: appName })}</a>
      </Button>
    );
  }
  switch (relation) {
    case "none":
      return (
        <Button size={size} loading={add.isPending} onClick={sendOrAccept}>
          <UserPlus data-icon="inline-start" />
          {t("friends.add")}
        </Button>
      );
    case "incoming":
      return (
        <span className="flex gap-2">
          <Button size={size} loading={add.isPending} disabled={remove.isPending} onClick={sendOrAccept}>
            <Check data-icon="inline-start" />
            {t("friends.accept")}
          </Button>
          <Button
            size={size}
            variant="outline"
            loading={remove.isPending}
            disabled={add.isPending}
            onClick={() => drop(t("friends.requestDeclined"))}
          >
            {t("friends.decline")}
          </Button>
        </span>
      );
    case "outgoing":
      return (
        <Button size={size} variant="outline" loading={remove.isPending} onClick={() => drop(t("friends.requestCancelled"))}>
          <X data-icon="inline-start" />
          {t("friends.cancel")}
        </Button>
      );
    case "friends":
      return (
        <ConfirmUnfriend
          person={person}
          trigger={
            <Button size={size} variant="outline" loading={remove.isPending}>
              <UserMinus data-icon="inline-start" />
              {t("friends.unfriend")}
            </Button>
          }
          onConfirm={() => drop(t("friends.removed"))}
        />
      );
    default:
      return null;
  }
}
