const key = "accounts:signInHeld";
const heldFor = 30_000;

/** Keeps the sign-in page from going on to the home provider for 30 seconds: in this tab once it went (back still
 * signed out, as with cookies blocked, it would loop), in every tab after a sign-out or leaving the app (the provider
 * may still have its session, and would sign them in again). */
export function hold(store: "sessionStorage" | "localStorage"): void {
  try {
    window[store].setItem(key, String(Date.now()));
  } catch {
    // Blocked site data: isHeld says held.
  }
}

/** Whether hold was called in the last 30 seconds, or couldn't be remembered. */
export function isHeld(): boolean {
  try {
    window.sessionStorage.setItem(`${key}:probe`, "");
    return [window.sessionStorage, window.localStorage].some((s) => Date.now() - Number(s.getItem(key)) < heldFor);
  } catch {
    return true;
  }
}
