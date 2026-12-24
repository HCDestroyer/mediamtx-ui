import { Button, useOverlayState } from "@heroui/react";
import { ResponsiveOverlay } from "../components/ResponsiveOverlay";
import { B } from "./common";

type Props = { title: string; text: string; action: string; onConfirm: () => void; onClose: () => void };

/** Asks before something saved is deleted. */
export function ConfirmRemove({ title, text, action, onConfirm, onClose }: Props) {
  const state = useOverlayState({ defaultOpen: true, onOpenChange: (open) => { if (!open) onClose(); } });
  return (
    <ResponsiveOverlay state={state} title={title} footer={
      <>
        <Button variant="ghost" onPress={() => state.close()}>{B.cancel}</Button>
        <Button variant="danger" onPress={() => { onConfirm(); state.close(); }} data-testid="booth-confirm-remove">{action}</Button>
      </>
    }>
      <p className="break-words text-sm">{text}</p>
    </ResponsiveOverlay>
  );
}
