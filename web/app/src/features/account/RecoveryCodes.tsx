import { useTranslation } from "react-i18next";
import { Button } from "@kipit-labs/kipitidy/button";
import { CopyButton } from "@kipit-labs/kipitidy/copy-button";
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";

/** The recovery codes, shown once: only their hashes are kept. */
export function RecoveryCodes({ codes, onDone }: { codes: string[]; onDone: () => void }) {
  const { t } = useTranslation();
  return (
    <>
      <DialogHeader>
        <DialogTitle>{t("mfa.codesTitle")}</DialogTitle>
        <DialogDescription>{t("mfa.codesDescription")}</DialogDescription>
      </DialogHeader>
      <ul aria-label={t("mfa.codesList")} className="grid grid-cols-2 gap-x-6 gap-y-1.5 rounded-lg border bg-muted/40 px-4 py-3 font-mono text-sm">
        {codes.map((c) => (
          <li key={c}>{c}</li>
        ))}
      </ul>
      <DialogFooter className="sm:justify-between">
        <CopyButton value={codes.join("\n")} label={t("mfa.copyCodes")} />
        <Button onClick={onDone}>{t("mfa.savedCodes")}</Button>
      </DialogFooter>
    </>
  );
}
