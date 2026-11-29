import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import { createInstance } from "i18next";
import type { ReactNode } from "react";
import { I18nextProvider, initReactI18next } from "react-i18next";
import { Toaster } from "sonner";
import { TooltipProvider } from "@kipit-labs/kipitidy/tooltip";
import { vi } from "vitest";

import type { SocialConfig } from "../context.js";
import { socialNamespace, socialResources } from "../i18n/index.js";
import { SocialProvider } from "../provider.js";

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

export function renderSocial(ui: ReactNode, config: Partial<SocialConfig> = {}, lng = "en") {
  const i18n = createInstance();
  void i18n.use(initReactI18next).init({ lng, resources: {}, initAsync: false, interpolation: { escapeValue: false } });
  for (const [l, r] of Object.entries(socialResources)) i18n.addResourceBundle(l, socialNamespace, r);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const onChange = vi.fn();
  const navigate = vi.fn();
  const result = render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={qc}>
        <SocialProvider
          apiBase="/api/social"
          appName="kipitrek"
          href={(p) => `/u/${p.id}`}
          viewerId="me"
          onChange={onChange}
          navigate={navigate}
          {...config}
        >
          <TooltipProvider>{ui}</TooltipProvider>
          <Toaster />
        </SocialProvider>
      </QueryClientProvider>
    </I18nextProvider>,
  );
  return { ...result, onChange, navigate, i18n };
}
