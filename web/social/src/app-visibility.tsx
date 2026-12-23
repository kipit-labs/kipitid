import { useTranslation } from "react-i18next";
import { Button } from "@kipit-labs/kipitidy/button";
import { Label } from "@kipit-labs/kipitidy/label";
import { Switch } from "@kipit-labs/kipitidy/switch";
import { useId } from "react";

import { useSocial } from "./context.js";
import type { Visibility } from "./types.gen.js";
import { VisibilityPicker } from "./visibility-picker.js";

export type AppVisibilityProps = {
  /** The visibility in force in this app. */
  value: Visibility;
  /** What the person set at kipitid. */
  kipitid: Visibility;
  /** Whether the app has its own, instead of following kipitid. */
  own: boolean;
  /** With own: nobody picked it here, the account kept it when it was linked, so kipitid can still make it stricter. */
  kept?: boolean;
  /** The app's own visibility, or null to follow kipitid. */
  onChange: (v: Visibility | null) => void;
  disabled?: boolean;
};

/** Who sees the person's posts in this app: the same as at kipitid, or the app's own choice. Saving is the app's. */
export function AppVisibility({ value, kipitid, own, kept, onChange, disabled }: AppVisibilityProps) {
  const { t } = useTranslation("social");
  const { appName } = useSocial();
  const id = useId();
  return (
    <div className="space-y-4">
      <div className="flex items-start justify-between gap-4">
        <div className="space-y-1">
          <Label htmlFor={id}>{t("visibility.follow", { value: t(`visibility.${kipitid}`) })}</Label>
          <p id={`${id}-hint`} className="text-sm text-muted-foreground">
            {own ? t(kept ? "visibility.kept" : "visibility.own", { app: appName }) : t(`visibility.profile_${kipitid}`)}
          </p>
        </div>
        {/* Turned off, the choice starts from what is in force: nobody sees more until the person picks it. */}
        <Switch id={id} aria-describedby={`${id}-hint`} checked={!own} disabled={disabled} onCheckedChange={(follow) => onChange(follow ? null : value)} />
      </div>
      {own && <VisibilityPicker of="profile" value={value} onChange={onChange} disabled={disabled} />}
      {/* The picker says nothing when the value in force is picked again. */}
      {own && kept && (
        <Button size="sm" variant="outline" disabled={disabled} onClick={() => onChange(value)}>
          {t("visibility.keep", { value: t(`visibility.${value}`) })}
        </Button>
      )}
    </div>
  );
}
