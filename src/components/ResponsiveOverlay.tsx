import type { FocusEvent, ReactNode } from "react";
import { Button, Modal, type UseOverlayStateReturn } from "@heroui/react";
import { t } from "../i18n/es";
import { DESKTOP_QUERY, useMediaQuery } from "../hooks/useMediaQuery";

interface ResponsiveOverlayProps {
  state: UseOverlayStateReturn;
  title: string;
  footer: ReactNode;
  children: ReactNode;
  /** xl: forms with groups side by side (48rem); md and lg are HeroUI's. */
  size?: "md" | "lg" | "xl";
  /**
   * The standard "Cancelar" button before the main action. Pass another label to rename it, or false when the
   * footer already has its own way out.
   */
  cancel?: string | false;
}

/** A dialog on desktop, a full-screen form on a phone. */
export function ResponsiveOverlay({ state, title, footer: action, children, size = "md", cancel }: ResponsiveOverlayProps) {
  const desktop = useMediaQuery(DESKTOP_QUERY);
  const footer = (
    <>
      {cancel === false ? null : (
        <Button variant="secondary" onPress={state.close}>
          {cancel ?? t.edit.cancel}
        </Button>
      )}
      {action}
    </>
  );
  if (desktop) {
    return (
      <Modal state={state}>
        <Modal.Backdrop>
          <Modal.Container size={size === "xl" ? "lg" : size} scroll="inside">
            <Modal.Dialog className={size === "xl" ? "!max-w-3xl" : undefined}>
              <Modal.CloseTrigger />
              <Modal.Header>
                <Modal.Heading>{title}</Modal.Heading>
              </Modal.Header>
              <Modal.Body>{children}</Modal.Body>
              <Modal.Footer>{footer}</Modal.Footer>
            </Modal.Dialog>
          </Modal.Container>
        </Modal.Backdrop>
      </Modal>
    );
  }
  // On a phone the form takes the whole screen: header on top, the fields scrolling in the middle, the actions pinned at
  // the bottom. The screen height follows the keyboard (dvh), and a field that gets focus is brought into view so what
  // is typed is never hidden behind the keyboard or pushed off the top. It sits above the toasts, which would
  // otherwise cover the buttons at the bottom.
  return (
    <Modal state={state}>
      <Modal.Backdrop className="!z-[200]">
        <Modal.Container size="full" scroll="inside" className="!p-0">
          <Modal.Dialog className="!m-0 flex !h-dvh !max-h-dvh !w-full !max-w-none flex-col !rounded-none">
            <Modal.CloseTrigger />
            <Modal.Header className="shrink-0 pr-12">
              <Modal.Heading>{title}</Modal.Heading>
            </Modal.Header>
            <Modal.Body className="min-h-0 flex-1 overflow-y-auto overscroll-contain">
              <div className="mx-auto w-full max-w-2xl pb-4" onFocus={keepInView}>{children}</div>
            </Modal.Body>
            <Modal.Footer className="mx-auto w-full max-w-2xl shrink-0 gap-2 pb-[max(0.75rem,env(safe-area-inset-bottom))] max-sm:[&>*]:flex-1">{footer}</Modal.Footer>
          </Modal.Dialog>
        </Modal.Container>
      </Modal.Backdrop>
    </Modal>
  );
}

/** Brings a field that just got focus to the middle of the scrolling body once the keyboard has resized the screen. */
function keepInView(event: FocusEvent<HTMLElement>) {
  const el = event.target;
  if (!(el instanceof HTMLElement) || !/^(INPUT|TEXTAREA|SELECT)$/.test(el.tagName)) return;
  window.setTimeout(() => el.scrollIntoView({ block: "center", behavior: "smooth" }), 300);
}
