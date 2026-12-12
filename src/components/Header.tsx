import { AccountMenu } from "./AccountMenu";
import { HelpButton } from "./HelpButton";
import { ConnectionChip } from "./ConnectionChip";
import { ServerSelector } from "./ServerSelector";
import { ThemeToggle } from "./ThemeToggle";

/**
 * Top bar. On mobile it carries the server selector (the sidebar is hidden);
 * on desktop the right side holds the network chip and quick actions.
 * Search (⌘K) and notifications arrive with the channel list in phase 2.
 */
export function Header() {
  return (
    <header className="sticky top-0 z-30 flex h-[var(--sticky-top)] items-center gap-3 border-b border-[var(--border)] bg-[var(--surface)] px-4 pt-[env(safe-area-inset-top,0px)] lg:px-6">
      <div className="w-44 min-w-0 lg:hidden">
        <ServerSelector />
      </div>
      <div className="flex-1" />
      <ConnectionChip />
      <HelpButton />
      <ThemeToggle />
      <AccountMenu />
    </header>
  );
}
