import { useId } from "react";
import { cn } from "@/lib/utils";

/** Squirtle's mark: a fast droplet with speed lines. Original artwork. */
export function LogoMark({ className }: { className?: string }) {
  const id = useId();
  const g = `sq-g-${id}`;
  return (
    <svg viewBox="0 0 40 40" className={cn("size-9", className)} aria-hidden="true">
      <defs>
        <linearGradient id={g} x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stopColor="#5a3cf0" />
          <stop offset="1" stopColor="#9a3fd6" />
        </linearGradient>
      </defs>
      <rect width="40" height="40" rx="12" fill={`url(#${g})`} />
      <path d="M8.5 15.5h5M6.5 20.5h5.5M8.5 25.5h4.5" stroke="#ffb59e" strokeWidth="2.4" strokeLinecap="round" />
      <path
        d="M22 7.5c4.7 5.4 7.8 9.7 7.8 13.7a7.8 7.8 0 0 1-15.6 0c0-4 3.1-8.3 7.8-13.7z"
        fill="white"
      />
      <path d="M19.2 22.6c1.7 1.9 4.8 1.8 5.8-.7" stroke={`url(#${g})`} strokeWidth="2.2" fill="none" strokeLinecap="round" />
    </svg>
  );
}

export function Logo({ className, compact = false }: { className?: string; compact?: boolean }) {
  return (
    <span className={cn("inline-flex items-center gap-2", className)}>
      <LogoMark />
      {!compact && (
        <span className="text-xl font-extrabold tracking-tight text-foreground">
          squirtle<span className="text-fizz">.</span>
        </span>
      )}
    </span>
  );
}
