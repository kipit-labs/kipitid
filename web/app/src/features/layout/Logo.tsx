import { useQuery } from "@tanstack/react-query";
import { cn } from "cn";

import { authQuery } from "@/lib/auth";
import { defaultName } from "@/lib/branding";

/** The logo and the instance's name. The logo's dark tile gets a light edge on a dark background, where it would vanish. */
export function Wordmark({ className, logoClassName }: { className?: string; logoClassName?: string }) {
  const name = useQuery(authQuery).data?.branding?.name || defaultName;
  return (
    <span className={cn("flex items-center gap-2 font-heading font-semibold", className)}>
      <img src="/logo.svg" alt="" className={cn("size-7 rounded-[27%] dark:ring-1 dark:ring-white/25", logoClassName)} />
      {name}
    </span>
  );
}
