import { useEffect, useState, type FormEvent } from "react";
import { Button, FieldError, Form, Input, Label, Modal, TextField } from "@heroui/react";
import { t } from "../i18n/es";
import { useTwoFactor } from "../store/twoFactor";

/** Asks for the verification code whenever a login to an agent needs it. Mounted once, at the root. */
export function TwoFactorPrompt() {
  const prompt = useTwoFactor((s) => s.prompt);
  return prompt ? <Dialog key={prompt.id} retry={prompt.retry} resolve={prompt.resolve} /> : null;
}

function Dialog({ retry, resolve }: { retry: boolean; resolve: (code: string | null) => void }) {
  const [code, setCode] = useState("");
  const [open, setOpen] = useState(true);
  useEffect(() => () => resolve(null), []); // eslint-disable-line react-hooks/exhaustive-deps -- closing without answering cancels

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (code.trim()) {
      setOpen(false);
      resolve(code.trim());
    }
  };
  const cancel = () => {
    setOpen(false);
    resolve(null);
  };

  return (
    <Modal isOpen={open} onOpenChange={(o) => !o && cancel()}>
      <Modal.Backdrop>
        <Modal.Container size="sm">
          <Modal.Dialog>
            <Modal.Header>
              <Modal.Heading>{t.twoFactor.promptTitle}</Modal.Heading>
            </Modal.Header>
            <Modal.Body>
              <Form id="two-factor-form" onSubmit={submit} className="flex flex-col gap-3" validationBehavior="aria">
                <p className="text-sm text-[var(--muted)]">{t.twoFactor.promptBody}</p>
                <TextField value={code} onChange={setCode} isInvalid={retry} autoFocus>
                  <Label>{t.twoFactor.code}</Label>
                  <Input inputMode="numeric" autoComplete="one-time-code" placeholder="123456" className="tracking-widest" />
                  <FieldError>{retry ? t.twoFactor.wrongCode : ""}</FieldError>
                </TextField>
                <p className="text-xs text-[var(--muted)]">{t.twoFactor.recoveryHint}</p>
              </Form>
            </Modal.Body>
            <Modal.Footer>
              <Button variant="tertiary" onPress={cancel}>{t.twoFactor.cancel}</Button>
              <Button variant="primary" type="submit" form="two-factor-form" isDisabled={!code.trim()}>{t.twoFactor.verify}</Button>
            </Modal.Footer>
          </Modal.Dialog>
        </Modal.Container>
      </Modal.Backdrop>
    </Modal>
  );
}
