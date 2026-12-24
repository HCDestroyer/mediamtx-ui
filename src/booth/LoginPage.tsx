import { useState } from "react";
import { Button, Card, FieldError, Input, Label, TextField } from "@heroui/react";
import { NodoRadioLogo } from "../components/NodoRadioLogo";
import { api, BoothError, type Session } from "./api";
import { B } from "./common";

const L = B.login;

/** The cloud booth's password. */
export function LoginPage({ session, onIn }: { session: Session; onIn: () => void }) {
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const enter = async () => {
    setBusy(true);
    setError("");
    try {
      await api.login(password);
      onIn();
    } catch (e) {
      setError(e instanceof BoothError && e.status === 429 ? L.wait : L.wrong);
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="flex min-h-dvh flex-col items-center justify-center gap-4 p-4">
      <NodoRadioLogo stacked className="h-44 w-auto" />
      <Card className="w-full max-w-sm">
        <Card.Header>
          <Card.Title>{L.title}</Card.Title>
          <Card.Description>{session.password ? L.help : L.noPassword}</Card.Description>
        </Card.Header>
        <Card.Content>
          <form className="flex flex-col gap-3" onSubmit={(e) => { e.preventDefault(); void enter(); }}>
            <TextField type="password" value={password} onChange={setPassword} validationBehavior="aria" isInvalid={!!error} isDisabled={!session.password} autoFocus>
              <Label>{L.password}</Label>
              <Input autoComplete="current-password" data-testid="booth-password" />
              <FieldError>{error}</FieldError>
            </TextField>
            <Button type="submit" variant="primary" isPending={busy} isDisabled={!password || !session.password}>{L.enter}</Button>
          </form>
        </Card.Content>
      </Card>
    </div>
  );
}
