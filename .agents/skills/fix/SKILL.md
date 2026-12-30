---
name: fix
description: Fix a kipitid bug end to end — reproduce it with a failing test, fix the root cause, test for real, report in the PR. Covers the server, the social, accounts and client modules and their UI packages. Takes a GitHub issue (number or URL) or a description. Use when the user asks to fix a bug or a regression, or invokes /fix <issue or description>.
---

# Fix

Input: a GitHub issue (`gh issue view <n> --comments`) or a description. Five phases, in order.

1. **Understand.** Restate what happens, what should happen and what says so (`README.md`, `docs/design.md`, `AGENTS.md`
   and the module's own `AGENTS.md`), and the code involved. A bug seen in an app may belong to a module here, or to the
   app: say which. Ask only when the expected behavior is genuinely unclear.
2. **Reproduce.** Write the regression test first, in the lowest layer that shows the bug (the test layer tables), and
   see it fail for the reason found. A bug every storage adapter could have goes into the contract (`accountstest.Run`,
   `socialtest.Run`), so the apps' stores are checked too. Can't reproduce: say what you tried and ask before changing
   code.
3. **Fix** the root cause once, in the shared code: grep every caller of what you change. Branch `fix/<short-name>` from
   `main`. The test passes, and still fails with the fix reverted. `make cover`, `make lint` and `make e2e` green, plus
   the scripts of each UI package touched.
4. **Test in real usage** as in the feature skill's phase 3: the reproduction is fixed and the normal path the fix
   touches still works, as an admin, a member and signed out where access is involved.
5. **Report.** PR body: `Fixes #<n>`, a short **What** (the bug and its root cause), the feature skill's `## Testing`
   section, and which releases carry the fix to the apps. A security bug: tell the user before opening a public issue or
   PR that describes it. Final message: the PR link and the table summary.
