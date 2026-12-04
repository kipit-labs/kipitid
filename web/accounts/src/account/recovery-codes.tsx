import { useQueryClient } from "@tanstack/react-query";
import { Button } from "@kipit-labs/kipitidy/button";
import { CopyButton } from "@kipit-labs/kipitidy/copy-button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";

import { accountsKeys, useFinishSignIn, useNewCodes } from "../state.js";
import { useT } from "../t.js";

/** The recovery codes, shown once: only their hashes are kept. A dialog's content. */
export function RecoveryCodes({ codes, onDone }: { codes: string[]; onDone: () => void }) {
  const { t } = useT();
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

/** The recovery codes the passkey of a sign-in just brought (an account made with one, a lost one replaced): shown
 * once, before the sign-in goes on. Mount it once, beside the app's pages. */
export function NewRecoveryCodes() {
  const qc = useQueryClient();
  const pending = useNewCodes();
  const finish = useFinishSignIn();
  const done = () => {
    if (!pending) return;
    qc.setQueryData(accountsKeys.newRecoveryCodes, null);
    void finish(pending.user, pending.to);
  };
  return (
    <Dialog open={!!pending} onOpenChange={(open) => !open && done()}>
      <DialogContent className="sm:max-w-md">{pending && <RecoveryCodes codes={pending.codes} onDone={done} />}</DialogContent>
    </Dialog>
  );
}
