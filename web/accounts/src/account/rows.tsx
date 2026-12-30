import { useState, type ComponentProps, type ReactNode } from "react";
import { Button } from "@kipit-labs/kipitidy/button";
import { Dialog, DialogContent, DialogTrigger } from "@kipit-labs/kipitidy/dialog";
import { SettingRow, SettingsGroup } from "@kipit-labs/kipitidy/settings-group";

import { useT } from "../t.js";
import { Grouped, useGrouped } from "./grouped.js";

/** Rows in a card of their own, or in the group they are already in: the account page groups its sections, an app's own
 * page places them one by one. */
export function Rows({ children, ...props }: ComponentProps<typeof SettingsGroup>) {
  if (useGrouped()) return children;
  return (
    <SettingsGroup {...props}>
      <Grouped value={true}>{children}</Grouped>
    </SettingsGroup>
  );
}

/** A setting changed in a dialog. children gets how to close it, and unmounts with it: a typed password doesn't stay. */
export function EditRow({
  label,
  value,
  hint,
  action,
  shown,
  children,
}: {
  label: string;
  value?: ReactNode;
  hint?: ReactNode;
  /** The button's whole name for screen readers, "Change email". */
  action: string;
  /** What the button shows of it, "Change" by default. */
  shown?: string;
  children: (close: () => void) => ReactNode;
}) {
  const { t } = useT();
  const [open, setOpen] = useState(false);
  return (
    <SettingRow label={label} value={value} hint={hint}>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogTrigger asChild>
          <Button size="sm" variant="outline" aria-label={action}>
            {shown ?? t("common.change")}
          </Button>
        </DialogTrigger>
        <DialogContent className="sm:max-w-md">{children(() => setOpen(false))}</DialogContent>
      </Dialog>
    </SettingRow>
  );
}
