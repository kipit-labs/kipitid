import type { ReactNode } from "react";
import { Loading } from "@kipit-labs/kipitidy/loading";

import type { AuthState } from "../api.js";
import { useAuthState } from "../state.js";
import { Unavailable } from "./unavailable.js";

/** What a signed-out page shows instead of its form when off(state) says the server turned it off: a loader until the
 * state is known, then Unavailable. null when the page is on. Call it after the page's hooks. */
export function useOff(off: (s: AuthState) => boolean | undefined): ReactNode {
  const state = useAuthState();
  if (!state.data) return <Loading className="min-h-svh items-center" />;
  return off(state.data) ? <Unavailable /> : null;
}
