import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import { createInstance } from "i18next";
import type { ReactNode } from "react";
import { I18nextProvider, initReactI18next } from "react-i18next";
import { Toaster } from "sonner";
import { TooltipProvider } from "@kipit-labs/kipitidy/tooltip";
import { vi } from "vitest";

import type { AuthState } from "../api.js";
import type { AccountsConfig } from "../context.js";
import { accountsNamespace, accountsResources } from "../i18n/index.js";
import { AccountsProvider } from "../provider.js";
import { accountsKeys } from "../state.js";
import type { Account } from "../types.gen.js";

type Reply = { status?: number; json?: unknown };
/** "METHOD url" to the reply, or a function of the request body. */
type Routes = Record<string, Reply | ((body: unknown) => Reply)>;

/** Answers fetch from routes and records each call; an unknown route is a test failure. */
export function mockApi(routes: Routes) {
  const calls: { method: string; url: string; body?: unknown }[] = [];
  const fetch = vi.fn(async (url: string, init: RequestInit = {}) => {
    const method = init.method ?? "GET";
    const body = init.body ? JSON.parse(String(init.body)) : undefined;
    calls.push({ method, url, body });
    const route = routes[`${method} ${url}`];
    if (!route) throw new Error(`unexpected ${method} ${url}`);
    const { status = 200, json } = typeof route === "function" ? route(body) : route;
    return new Response(status === 204 ? null : JSON.stringify(json), { status });
  });
  vi.stubGlobal("fetch", fetch);
  return calls;
}

export const me: Account = { id: "me", email: "me@example.com", name: "Me", groups: ["admin"], language: "en", createdAt: "2026-11-01T00:00:00Z", mfa: true };

export const state = (s: Partial<AuthState> = {}): AuthState => ({
  setupRequired: false,
  registrationOpen: true,
  emailEnabled: true,
  passkeys: false,
  ...s,
});

type Options = { config?: Partial<AccountsConfig>; lng?: string; auth?: AuthState; stepUp?: string | false; own?: Record<string, unknown> };

/** Renders ui in the package's providers; auth seeds the sign-in state, own the app's default namespace. */
export function renderAccounts(ui: ReactNode, { config = {}, lng = "en", auth = state({ user: me }), stepUp, own = {} }: Options = {}) {
  const i18n = createInstance();
  void i18n.use(initReactI18next).init({ lng, resources: { [lng]: { translation: own } }, initAsync: false, interpolation: { escapeValue: false } });
  for (const [l, r] of Object.entries(accountsResources)) i18n.addResourceBundle(l, accountsNamespace, r);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  qc.setQueryData(accountsKeys.state, auth);
  if (stepUp !== undefined) qc.setQueryData(accountsKeys.stepUp, stepUp);
  const navigate = vi.fn();
  const result = render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={qc}>
        <AccountsProvider appName="kipitfit" navigate={navigate} {...config}>
          <TooltipProvider>{ui}</TooltipProvider>
          <Toaster />
        </AccountsProvider>
      </QueryClientProvider>
    </I18nextProvider>,
  );
  return { ...result, navigate, qc, i18n };
}
