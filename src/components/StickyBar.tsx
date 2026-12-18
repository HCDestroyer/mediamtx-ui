import type { ReactNode } from "react";

/**
 * The search and filters of a list: they keep their place under the header while only the list scrolls. Their rows
 * wrap onto more lines on a narrow screen, never scroll sideways.
 */
export function StickyBar({ children, label, testId }: { children: ReactNode; label?: string; testId?: string }) {
  return (
    <div role="search" aria-label={label} data-testid={testId}
      className="sticky top-[calc(var(--sticky-top)+0.5rem)] z-20 flex min-w-0 flex-col gap-3 rounded-2xl border border-[var(--border)] bg-[color-mix(in_oklab,var(--surface)_88%,transparent)] p-3 shadow-[0_8px_24px_-16px_rgba(0,0,0,0.5)] backdrop-blur-md">
      {children}
    </div>
  );
}
