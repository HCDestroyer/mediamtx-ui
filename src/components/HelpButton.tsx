import { Button } from "@heroui/react";
import { CircleHelp } from "lucide-react";
import { t } from "../i18n/es";
import { useHelp, type HelpFilter } from "../store/help";

/** Opens the help drawer, optionally already filtered to inputs or outputs. */
export function HelpButton({ filter = "all", label = t.help.open }: { filter?: HelpFilter; label?: string }) {
  const show = useHelp((s) => s.show);
  return (
    <Button isIconOnly variant="ghost" size="sm" aria-label={label} onPress={() => show(filter)}>
      <CircleHelp size={18} aria-hidden />
    </Button>
  );
}
