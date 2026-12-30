import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { PersonAvatar } from "@kipit-labs/kipitidy/person-avatar";

import { BlockButton } from "./block-button.js";
import { useNamed, useNotJoined, usePicture } from "./context.js";
import { FriendButton } from "./friend-button.js";
import { PersonMenu } from "./person-menu.js";
import type { Profile } from "./types.gen.js";

export type ProfileHeaderProps = {
  profile: Profile;
  /** Under the name, e.g. "Hiking since May 2024". */
  meta?: ReactNode;
  /** The app's buttons next to the friend action, e.g. copy link or edit profile. */
  actions?: ReactNode;
  /** The name's heading level, under the page's own title; 2 by default. */
  headingLevel?: 1 | 2 | 3 | 4 | 5 | 6;
};

/** A person's avatar, name, friend action and a menu to unfriend or block, and why their posts don't show when they don't. */
export function ProfileHeader({ profile, meta, actions, headingLevel = 2 }: ProfileHeaderProps) {
  const Heading = `h${headingLevel}` as const;
  const { t } = useTranslation("social");
  const user = useNamed()(profile.user);
  const picture = usePicture()(profile.user);
  const self = profile.relation === "self";
  const notJoined = useNotJoined()(profile.user);
  let hidden: string | null = null;
  if (!profile.canView && !self) {
    hidden =
      profile.relation === "blocked"
        ? t("profile.blocked", { name: user.name })
        : profile.visibility === "private"
          ? t("profile.hidden_private", { name: user.name })
          : profile.relation === "outgoing"
            ? t("profile.requestWaiting", { name: user.name })
            : t("profile.hidden_friends", { name: user.name });
  }
  return (
    <header className="space-y-3">
      <div className="flex flex-wrap items-center gap-4">
        <PersonAvatar person={user} src={picture} className="size-16" />
        <div className="min-w-0 flex-[1_1_12rem]">
          <Heading className="truncate text-2xl font-semibold">{user.name}</Heading>
          {notJoined && <p className="text-sm text-muted-foreground">{notJoined}</p>}
          {meta && <div className="text-sm text-muted-foreground">{meta}</div>}
        </div>
        <div className="flex flex-wrap gap-2">
          {actions}
          {profile.relation !== "friends" && <FriendButton person={profile.user} relation={profile.relation} size="default" />}
          {profile.relation === "blocked" && <BlockButton person={profile.user} relation="blocked" size="default" />}
          <PersonMenu person={profile.user} relation={profile.relation} />
        </div>
      </div>
      {self && <p className="text-sm text-muted-foreground">{t("profile.you")}</p>}
      {profile.relation === "friends" && <p className="text-sm text-muted-foreground">{t("profile.friends")}</p>}
      {hidden && <p className="text-sm text-muted-foreground">{hidden}</p>}
    </header>
  );
}
