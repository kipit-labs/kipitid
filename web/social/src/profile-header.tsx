import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { PersonAvatar } from "@kipit-labs/kipitidy/person-avatar";

import { useNamed } from "./context.js";
import { FriendButton } from "./friend-button.js";
import type { Profile } from "./types.gen.js";

export type ProfileHeaderProps = {
  profile: Profile;
  /** Under the name, e.g. "Hiking since May 2024". */
  meta?: ReactNode;
  /** The app's buttons next to the friend action, e.g. copy link or edit profile. */
  actions?: ReactNode;
};

/** A person's avatar, name and friend action, and why their posts don't show when they don't. */
export function ProfileHeader({ profile, meta, actions }: ProfileHeaderProps) {
  const { t } = useTranslation("social");
  const user = useNamed()(profile.user);
  const self = profile.relation === "self";
  let hidden: string | null = null;
  if (!profile.canView && !self) {
    hidden =
      profile.visibility === "private"
        ? t("profile.hidden_private", { name: user.name })
        : profile.relation === "outgoing"
          ? t("profile.requestWaiting", { name: user.name })
          : t("profile.hidden_friends", { name: user.name });
  }
  return (
    <header className="space-y-3">
      <div className="flex flex-wrap items-center gap-4">
        <PersonAvatar person={user} className="size-16" />
        <div className="min-w-0 flex-1">
          <h1 className="truncate text-2xl font-semibold">{user.name}</h1>
          {meta && <div className="text-sm text-muted-foreground">{meta}</div>}
        </div>
        <div className="flex flex-wrap gap-2">
          {actions}
          <FriendButton person={profile.user} relation={profile.relation} size="default" />
        </div>
      </div>
      {self && <p className="text-sm text-muted-foreground">{t("profile.you")}</p>}
      {hidden && <p className="text-sm text-muted-foreground">{hidden}</p>}
    </header>
  );
}
