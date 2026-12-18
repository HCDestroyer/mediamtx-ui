import type { ReactNode } from "react";

interface NavLinkProps {
  href: string;
  active: boolean;
  className?: string;
  children: ReactNode;
  onClick?: () => void;
  /** Accessible name and tooltip, for a link that shows only an icon. */
  label?: string;
}

/** Plain anchor so navigation works with the hash router and keeps link semantics. */
export function NavLink({ href, active, className = "", children, onClick, label }: NavLinkProps) {
  return (
    <a
      href={href}
      aria-current={active ? "page" : undefined}
      aria-label={label}
      title={label}
      onClick={onClick}
      className={`outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus)] ${className}`}
    >
      {children}
    </a>
  );
}
