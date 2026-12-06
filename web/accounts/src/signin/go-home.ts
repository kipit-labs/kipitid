import { useEffect, useState } from "react";

import { useAccounts } from "../context.js";
import { useAuthState, useExternalError } from "../state.js";
import { hold, isHeld } from "./hold.js";

/** Sends the browser on to the home provider when it is the only way in, and back to this page: true while it leaves.
 * It stays after a failure there, to say why, and while held (hold). */
export function useGoHome(): boolean {
  const { home } = useAccounts();
  const { localOff, providers } = useAuthState().data ?? {};
  const failed = useExternalError();
  const [held] = useState(isHeld);
  const start = localOff && !providers?.length && !failed && !held ? home?.start : undefined;
  useEffect(() => {
    if (!start) return;
    // This tab only: the others still go there on their own.
    hold("sessionStorage");
    window.location.replace(`${start}?next=${encodeURIComponent(window.location.pathname + window.location.search)}`);
  }, [start]);
  return !!start;
}
