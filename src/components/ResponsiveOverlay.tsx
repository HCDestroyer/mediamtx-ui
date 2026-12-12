import type { ReactNode } from "react";
import { Button, Drawer, Modal, type UseOverlayStateReturn } from "@heroui/react";
import { t } from "../i18n/es";
import { DESKTOP_QUERY, useMediaQuery } from "../hooks/useMediaQuery";

interface ResponsiveOverlayProps {
  state: UseOverlayStateReturn;
  title: string;
  footer: ReactNode;
  children: ReactNode;
  size?: "md" | "lg";
  /**
   * The standard "Cancelar" button before the main action. Pass another label to rename it, or false when the
   * footer already has its own way out.
   */
  cancel?: string | false;
}

/** Modal on desktop, bottom Drawer on mobile. */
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
          <Modal.Container size={size} scroll="inside">
            <Modal.Dialog>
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
  return (
    <Drawer state={state}>
      <Drawer.Backdrop>
        <Drawer.Content placement="bottom">
          <Drawer.Dialog>
            <Drawer.Handle />
            <Drawer.Header>
              <Drawer.Heading>{title}</Drawer.Heading>
            </Drawer.Header>
            <Drawer.Body>{children}</Drawer.Body>
            <Drawer.Footer>{footer}</Drawer.Footer>
          </Drawer.Dialog>
        </Drawer.Content>
      </Drawer.Backdrop>
    </Drawer>
  );
}
