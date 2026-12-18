import { Dropdown, toast } from "@heroui/react";
import { roleLabel } from "../store/account";
import { LogOut, User } from "lucide-react";
import { useActiveAgent } from "../hooks/useAgentClient";
import { useSignOut } from "../hooks/useSignOut";
import { fmt, t } from "../i18n/es";
import { useAccount } from "../store/account";

/**
 * Account entry of the top bar: profile and logout. Hidden when the server is used with the API token. Logout stays
 * available while the account cannot be read (wrong stored password after a change elsewhere, rate limited), since
 * that is exactly when the user needs to sign out and in again.
 */
export function AccountMenu() {
  const account = useAccount((s) => s.user);
  const { agent } = useActiveAgent();
  const signOut = useSignOut();
  const name = account?.name ?? (agent && !agent.token ? agent.username : undefined);
  if (!signOut || !name) return null;

  const logout = async () => {
    await signOut(false);
    toast.success(t.account.loggedOut);
  };

  return (
    <Dropdown>
      <Dropdown.Trigger
        aria-label={fmt(t.account.signedInAs, { user: name })}
        className="inline-flex h-9 items-center gap-2 rounded-xl px-2 text-sm hover:bg-[var(--surface-secondary)]"
        data-testid="account-menu"
      >
        <User size={18} aria-hidden />
        <span className="hidden max-w-32 truncate font-medium sm:inline">{name}</span>
      </Dropdown.Trigger>
      <Dropdown.Popover>
        <Dropdown.Menu
          aria-label={t.account.menu}
          onAction={(key) => {
            if (key === "profile") window.location.hash = "#/profile";
            if (key === "logout") void logout();
          }}
        >
          <Dropdown.Item id="profile" textValue={t.account.profile}>
            <span className="flex flex-col">
              <span className="font-semibold">{t.account.profile}</span>
              <span className="text-xs text-[var(--muted)]">{account ? `${account.name} · ${roleLabel(account.role, account.roleName)}` : name}</span>
            </span>
          </Dropdown.Item>
          <Dropdown.Item id="logout" textValue={t.account.logout}>
            <span className="flex items-center gap-2"><LogOut size={14} aria-hidden /> {t.account.logout}</span>
          </Dropdown.Item>
        </Dropdown.Menu>
      </Dropdown.Popover>
    </Dropdown>
  );
}
