import { useQuery } from "@tanstack/react-query";
import { cn } from "cn";

import { authQuery } from "@/lib/auth";
import { defaultName, logoURL } from "@/lib/branding";

/** The instance's logo and name. kipitid's dark tile gets a light edge on a dark background, where it would vanish;
 * an instance's own logo shows as it is. */
export function Wordmark({ className, logoClassName }: { className?: string; logoClassName?: string }) {
  const branding = useQuery(authQuery).data?.branding ?? {};
  const name = branding.name || defaultName;
  return (
    <span className={cn("flex items-center gap-2 font-heading font-semibold", className)}>
      <img src={logoURL(branding)} alt="" className={cn("size-7 object-contain", !branding.logo && "rounded-[27%] dark:ring-1 dark:ring-white/25", logoClassName)} />
      {name}
    </span>
  );
}
