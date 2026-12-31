import { cn } from "cn";

import type { OpenApp } from "@/lib/api";
import { kipitApp } from "@/lib/apps";

const kipitLogos = Object.fromEntries(
  Object.entries(import.meta.glob<string>("./logos/*.svg", { eager: true, query: "?url", import: "default" })).map(([path, url]) => [path.slice("./logos/".length, -".svg".length), url]),
);

// White text reads on each (4.5:1 at least).
const colors = ["bg-[#4053c9]", "bg-[#0f7a62]", "bg-[#a8501a]", "bg-[#0b6f9e]", "bg-[#7a4bb5]", "bg-[#b03a5b]", "bg-[#4d7510]"];

/** An app's logo: the one an admin gave it, a kipit app's own, else the first letter of its name. Beside its name, so
 * hidden from screen readers. */
export function AppLogo({ app, className }: { app: Pick<OpenApp, "id" | "name" | "logo">; className?: string }) {
  const own = kipitApp(app, Object.keys(kipitLogos));
  const src = app.logo ? `/api/me/open-apps/${encodeURIComponent(app.id)}/logo?v=${encodeURIComponent(app.logo)}` : own && kipitLogos[own];
  if (src) return <img src={src} alt="" className={cn("size-12 shrink-0 object-contain", own && !app.logo && "rounded-[27%] dark:ring-1 dark:ring-white/25", className)} />;
  const color = colors[[...app.id].reduce((n, c) => n + c.charCodeAt(0), 0) % colors.length];
  return (
    <span aria-hidden className={cn("flex size-12 shrink-0 items-center justify-center rounded-[27%] text-xl font-semibold text-white", color, className)}>
      {[...app.name][0]?.toUpperCase()}
    </span>
  );
}
