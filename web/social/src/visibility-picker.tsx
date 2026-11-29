import { useTranslation } from "react-i18next";
import { Segmented, SegmentedItem } from "@kipit-labs/kipitidy/segmented";

import type { Visibility } from "./types.gen.js";

const visibilities: Visibility[] = ["private", "friends", "public"];

export type VisibilityPickerProps = {
  value: Visibility;
  onChange: (v: Visibility) => void;
  /** Whose visibility, for the hint's wording: the profile's (all their posts) or one item's. */
  of: "profile" | "item";
  /** Defaults to "Who can see it". */
  legend?: string;
  disabled?: boolean;
};

/** Only me, friends or everyone, with what the choice means. Saving it is the app's: it owns the route. */
export function VisibilityPicker({ value, onChange, of, legend, disabled }: VisibilityPickerProps) {
  const { t } = useTranslation("social");
  return (
    <fieldset className="space-y-2" disabled={disabled}>
      <legend className="mb-2 text-sm font-medium">{legend ?? t("visibility.legend")}</legend>
      <Segmented value={value} onValueChange={(v) => v && onChange(v as Visibility)} disabled={disabled} className="w-full">
        {visibilities.map((v) => (
          <SegmentedItem key={v} value={v} className="flex-1">
            {t(`visibility.${v}`)}
          </SegmentedItem>
        ))}
      </Segmented>
      <p className="text-sm text-muted-foreground">{t(`visibility.${of}_${value}`)}</p>
    </fieldset>
  );
}
