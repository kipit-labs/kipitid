import { Check } from "lucide-react";
import type { CSSProperties } from "react";
import { useTranslation } from "react-i18next";
import { cn } from "cn";
import { ColorField } from "@kipit-labs/kipitidy/color-field";
import { Segmented, SegmentedItem } from "@kipit-labs/kipitidy/segmented";
import { SettingRow } from "@kipit-labs/kipitidy/settings-group";

import type { Theme } from "@/lib/api";
import { fonts, radii } from "@/lib/branding";
import { defaults, type FormTheme } from "@/lib/theme";

// Swatches readable in their theme: darker ones on white, lighter ones on dark surfaces.
const lightSwatches = ["#4f46e5", "#2563eb", "#0e7490", "#047857", "#b45309", "#e11d48", "#7c3aed"];
const darkSwatches = ["#818cf8", "#60a5fa", "#22d3ee", "#34d399", "#fbbf24", "#fb7185", "#a78bfa"];
const tintSwatches = ["#4c566a", "#1e3a8a", "#0f766e", "#166534", "#a16207", "#be123c", "#6b21a8"];

/** A preset drawn in its own colours, corners and font: light theme on the left, dark on the right. */
export function PresetTile({ id, theme, selected, onClick }: { id: string; theme: Theme; selected: boolean; onClick: () => void }) {
  const { t } = useTranslation();
  const radius = radii[theme.radius ?? "medium"];
  const light = theme.tint ? `color-mix(in oklab, ${theme.tint} 10%, white)` : "#fafafa";
  const dark = theme.tint ? `color-mix(in oklab, ${theme.tint} 14%, #18181b)` : "#27272a";
  return (
    <button
      type="button"
      onClick={onClick}
      aria-pressed={selected}
      className={cn(
        "flex flex-col gap-2 rounded-xl border p-2 text-left transition-colors outline-none hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring",
        selected && "border-primary ring-1 ring-primary",
      )}
    >
      <span aria-hidden className="grid h-14 grid-cols-2 overflow-hidden rounded-lg border">
        <span className="flex items-end p-2" style={{ background: light }}>
          <span className="h-3 w-8" style={{ background: theme.accent ?? "#c81e6f", borderRadius: `calc(${radius} * 0.5)` }} />
        </span>
        <span className="flex items-end p-2" style={{ background: dark }}>
          <span className="h-3 w-8" style={{ background: theme.accentDark ?? "#ff4fa3", borderRadius: `calc(${radius} * 0.5)` }} />
        </span>
      </span>
      <span className="flex items-center justify-between px-0.5 text-sm font-medium" style={{ fontFamily: fonts[theme.font ?? "geist"] }}>
        {t(`admin.preset_${id}`)}
        {selected && <Check className="size-4 text-primary" />}
      </span>
    </button>
  );
}

/** The three colours, each with swatches, the system picker and a hex field. */
export function Colours({ form, set }: { form: FormTheme; set: (k: keyof FormTheme, v: string) => void }) {
  const { t } = useTranslation();
  // One line each where there is room: the name, the swatches, the hex field.
  const className = "sm:grid sm:grid-cols-[minmax(0,1fr)_auto_8rem] sm:items-center sm:gap-x-5 sm:space-y-0";
  const common = { className, hexLabel: t("admin.hex"), pickLabel: t("admin.pickColour"), invalidMessage: t("admin.hexInvalid") };
  return (
    <>
      <ColorField
        {...common}
        label={t("admin.accent")}
        description={t("admin.accentHint")}
        emptyLabel={t("admin.kipitidRose")}
        swatches={lightSwatches}
        value={form.accent}
        onChange={(v) => set("accent", v)}
      />
      <ColorField
        {...common}
        label={t("admin.accentDark")}
        description={t("admin.accentDarkHint")}
        emptyLabel={t("admin.kipitidRose")}
        swatches={darkSwatches}
        value={form.accentDark}
        onChange={(v) => set("accentDark", v)}
      />
      <ColorField
        {...common}
        label={t("admin.tint")}
        description={t("admin.tintHint")}
        emptyLabel={t("admin.neutralGrey")}
        swatches={tintSwatches}
        value={form.tint}
        onChange={(v) => set("tint", v)}
      />
    </>
  );
}

/** Corners, font and density, one choice each. */
export function ShapeAndType({ form, set }: { form: FormTheme; set: (k: keyof FormTheme, v: string) => void }) {
  const { t } = useTranslation();
  const choice = (k: "radius" | "font" | "density", options: string[], itemStyle?: (v: string) => CSSProperties) => (
    <SettingRow label={t(`admin.${k}`)}>
      <Segmented value={form[k] || defaults[k]!} onValueChange={(v) => set(k, v)} aria-label={t(`admin.${k}`)}>
        {options.map((v) => (
          <SegmentedItem key={v} value={v} style={itemStyle?.(v)}>
            {t(`admin.${k}_${v}`)}
          </SegmentedItem>
        ))}
      </Segmented>
    </SettingRow>
  );
  return (
    <>
      {choice("radius", Object.keys(radii))}
      {choice("font", Object.keys(fonts), (v) => ({ fontFamily: fonts[v as keyof typeof fonts] }))}
      {choice("density", ["comfortable", "compact"])}
    </>
  );
}
