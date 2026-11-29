import { ThumbsUp } from "lucide-react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";

import { useSocial } from "./context.js";
import { useErrorMessage } from "./errors.js";
import { useKudos } from "./hooks.js";

export type KudosButtonProps = {
  /** The item's API path, e.g. "/api/hikes/42". */
  path: string;
  /** The item's counts, from the app's own item JSON (social.Counts). */
  kudos: number;
  kudoed: boolean;
  /** The item's owner: no kudos to yourself. */
  ownerId: string;
};

/**
 * Kudos on an item: a toggle, pressed when the viewer gave some. Signed out or on their own item, the viewer only
 * sees the count, and nothing when there is none. The counts come from the app, which refetches them in onChange.
 */
export function KudosButton({ path, kudos, kudoed, ownerId }: KudosButtonProps) {
  const { t } = useTranslation("social");
  const { viewerId } = useSocial();
  const errorMessage = useErrorMessage();
  const toggle = useKudos(path);
  const label = t("kudos.count", { count: kudos });

  if (viewerId === undefined || viewerId === ownerId) {
    if (kudos === 0) return null;
    return (
      <span className="inline-flex items-center gap-1 px-2 text-sm text-muted-foreground tabular-nums">
        <ThumbsUp aria-hidden className="size-4" />
        <span aria-hidden>{kudos}</span>
        <span className="sr-only">{label}</span>
      </span>
    );
  }
  return (
    <Button
      variant="ghost"
      size="sm"
      aria-pressed={kudoed}
      aria-label={label}
      loading={toggle.isPending}
      onClick={() => toggle.mutate(!kudoed, { onError: (err) => toast.error(errorMessage(err, t("kudos.failed"))) })}
      className={kudoed ? "text-primary" : undefined}
    >
      <ThumbsUp data-icon="inline-start" className={kudoed ? "fill-current" : undefined} />
      <span className="tabular-nums">{kudos}</span>
    </Button>
  );
}
