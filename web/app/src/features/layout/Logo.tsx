import { cn } from "cn";

/** The logo and the name. The logo's dark tile gets a light edge on a dark background, where it would vanish. */
export function Wordmark({ className, logoClassName }: { className?: string; logoClassName?: string }) {
  return (
    <span className={cn("flex items-center gap-2 font-heading font-semibold", className)}>
      <img src="/logo.svg" alt="" className={cn("size-7 rounded-[27%] dark:ring-1 dark:ring-white/25", logoClassName)} />
      kipitid
    </span>
  );
}
