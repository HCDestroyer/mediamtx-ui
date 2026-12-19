import { AccountMenu } from "./AccountMenu";
import { HelpButton } from "./HelpButton";
import { ConnectionChip } from "./ConnectionChip";
import { ServerSelector } from "./ServerSelector";
import { ThemeToggle } from "./ThemeToggle";

/**
 * Top bar. On mobile it carries the server selector (the sidebar is hidden) and the network chip shrinks to its icon;
 * on desktop the right side holds the network chip and quick actions.
 * Search (⌘K) and notifications arrive with the channel list in phase 2.
 */
export function Header() {
  return (
    <header className="sticky top-0 z-30 flex h-[var(--sticky-top)] items-center gap-3 border-b border-[var(--border)] bg-[var(--surface)] px-4 pt-[env(safe-area-inset-top,0px)] lg:px-6">
      {/* On a phone the selector takes the room the icons leave; from sm up it keeps a sensible width. */}
      <div className="min-w-0 flex-1 sm:max-w-60 lg:hidden">
        <ServerSelector />
      </div>
      <div className="hidden flex-1 sm:block" />
      <ConnectionChip />
      <HelpButton />
      <ThemeToggle />
      <AccountMenu />
    </header>
  );
}
