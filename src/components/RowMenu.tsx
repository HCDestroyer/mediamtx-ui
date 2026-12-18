import { Dropdown } from "@heroui/react";
import { buttonVariants } from "@heroui/styles";
import { Ellipsis, type LucideIcon } from "lucide-react";

export interface RowAction {
  id: string;
  label: string;
  icon?: LucideIcon;
  /** Destructive: shown last, in the danger colour. */
  danger?: boolean;
  onAction: () => void;
}

/**
 * The actions of one row or card behind a single "⋯" button: the row keeps its main action in sight and the rest in
 * a contextual menu, instead of a strip of icons to guess.
 */
export function RowMenu({ label, actions }: { label: string; actions: Array<RowAction | false | null | undefined> }) {
  const list = actions.filter((a): a is RowAction => Boolean(a));
  if (list.length === 0) return null;
  const ordered = [...list.filter((a) => !a.danger), ...list.filter((a) => a.danger)];
  return (
    <Dropdown>
      <Dropdown.Trigger aria-label={label} className={`${buttonVariants({ variant: "ghost", size: "sm", isIconOnly: true })} inline-flex items-center justify-center`}>
        <Ellipsis size={16} aria-hidden />
      </Dropdown.Trigger>
      <Dropdown.Popover placement="bottom end">
        <Dropdown.Menu aria-label={label} onAction={(key) => ordered.find((a) => a.id === String(key))?.onAction()}>
          {ordered.map((a) => (
            <Dropdown.Item key={a.id} id={a.id} textValue={a.label} className={a.danger ? "text-[var(--danger)]" : ""}>
              <span className="flex items-center gap-2.5">
                {a.icon ? <a.icon size={15} aria-hidden /> : null}
                <span>{a.label}</span>
              </span>
            </Dropdown.Item>
          ))}
        </Dropdown.Menu>
      </Dropdown.Popover>
    </Dropdown>
  );
}
