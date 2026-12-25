import { useEffect, useState, type FormEvent } from "react";
import { Button, FieldError, Form, Input, Label, Modal, TextField } from "@heroui/react";
import { t } from "../i18n/es";
import { useConfirmPassword } from "../store/confirmPassword";

/** Asks for the password again when an agent wants it before a change. Mounted once, at the root. */
export function ConfirmPasswordPrompt() {
  const prompt = useConfirmPassword((s) => s.prompt);
  return prompt ? <Dialog key={prompt.id} retry={prompt.retry} resolve={prompt.resolve} /> : null;
}

function Dialog({ retry, resolve }: { retry: boolean; resolve: (password: string | null) => void }) {
  const [password, setPassword] = useState("");
  const [open, setOpen] = useState(true);
  useEffect(() => () => resolve(null), []); // eslint-disable-line react-hooks/exhaustive-deps -- closing without answering cancels

  const answer = (value: string | null) => {
    setOpen(false);
    resolve(value);
  };
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (password) answer(password);
  };

  return (
    <Modal isOpen={open} onOpenChange={(o) => !o && answer(null)}>
      <Modal.Backdrop>
        <Modal.Container size="sm">
          <Modal.Dialog>
            <Modal.Header>
              <Modal.Heading>{t.confirmPassword.title}</Modal.Heading>
            </Modal.Header>
            <Modal.Body>
              <Form id="confirm-password-form" onSubmit={submit} className="flex flex-col gap-3" validationBehavior="aria">
                <p className="text-sm text-[var(--muted)]">{t.confirmPassword.body}</p>
                <TextField value={password} onChange={setPassword} isInvalid={retry && !password} autoFocus>
                  <Label>{t.confirmPassword.label}</Label>
                  <Input type="password" autoComplete="current-password" data-testid="confirm-password" />
                  <FieldError>{retry ? t.confirmPassword.wrong : ""}</FieldError>
                </TextField>
              </Form>
            </Modal.Body>
            <Modal.Footer>
              <Button variant="tertiary" onPress={() => answer(null)}>{t.confirmPassword.cancel}</Button>
              <Button variant="primary" type="submit" form="confirm-password-form" isDisabled={!password} data-testid="confirm-password-ok">{t.confirmPassword.ok}</Button>
            </Modal.Footer>
          </Modal.Dialog>
        </Modal.Container>
      </Modal.Backdrop>
    </Modal>
  );
}
