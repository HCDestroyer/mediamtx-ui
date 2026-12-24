import { Button, useOverlayState } from "@heroui/react";
import { ResponsiveOverlay } from "../components/ResponsiveOverlay";

type Props = { title: string; text: string; action: string; onConfirm: () => void; onClose: () => void; go?: boolean };

/** Asks before something that a stray click must not do: deleting, or going on and off the air (`go`: nothing is lost). */
export function ConfirmRemove({ title, text, action, onConfirm, onClose, go }: Props) {
  const state = useOverlayState({ defaultOpen: true, onOpenChange: (open) => { if (!open) onClose(); } });
  return (
    <ResponsiveOverlay state={state} title={title} footer={
      <Button variant={go ? "primary" : "danger"} onPress={() => { onConfirm(); state.close(); }} data-testid="booth-confirm-remove">{action}</Button>
    }>
      <p className="break-words text-sm">{text}</p>
    </ResponsiveOverlay>
  );
}
