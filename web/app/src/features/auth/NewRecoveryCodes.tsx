import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Dialog, DialogContent } from "@kipit-labs/kipitidy/dialog";

import { RecoveryCodes } from "@/features/account/RecoveryCodes";
import { newCodesQuery, useFinishSignIn } from "@/lib/auth";

/** The recovery codes the passkey of a sign-in just brought (an account made with one, a lost one replaced): shown
 * once, before the sign-in goes on. */
export function NewRecoveryCodes() {
  const qc = useQueryClient();
  const pending = useQuery(newCodesQuery).data;
  const finish = useFinishSignIn();
  const done = () => {
    if (!pending) return;
    qc.setQueryData(newCodesQuery.queryKey, null);
    finish(pending.user, pending.authRequest);
  };
  return (
    <Dialog open={!!pending} onOpenChange={(open) => !open && done()}>
      <DialogContent className="sm:max-w-md">{pending && <RecoveryCodes codes={pending.codes} onDone={done} />}</DialogContent>
    </Dialog>
  );
}
