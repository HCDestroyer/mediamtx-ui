import { useState } from "react";
import { Button, Card, Description, FieldError, Input, Label, TextField, toast } from "@heroui/react";
import { api, BoothError, type UpdateView, type WindowView } from "./api";
import { B, errorText, useCanSave, usePoll } from "./common";
import { BackupCard } from "./BackupCard";
import { RemoteCard } from "./RemoteCard";
import { UpdateCard } from "./UpdateCard";
import { SwitchField } from "../components/SwitchField";

const S = B.settings;

type Props = { cloud: boolean; update: { data: UpdateView | null; reload: () => void }; onRestored: () => void };

/** The program itself: its window on this computer or the cloud booth's password, its version and its copies. */
export function SettingsPage({ cloud, update, onRestored }: Props) {
  const canSave = useCanSave();
  return (
    <div className="flex flex-col gap-4">
      <header>
        <h1 className="text-2xl font-black">{S.title}</h1>
        <p className="text-sm text-[var(--muted)]">{S.help}</p>
      </header>
      {cloud ? <PasswordCard /> : <ProgramCard />}
      <RemoteCard />
      {update.data ? <UpdateCard update={update.data} reload={update.reload} /> : null}
      {canSave ? <BackupCard onRestored={onRestored} /> : null}
    </div>
  );
}

function ProgramCard() {
  const win = usePoll(api.window, 0);
  const st = win.data;
  const set = async (p: Partial<WindowView>) => {
    if (!st) return;
    try {
      await api.setWindow({ ...st, ...p });
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    }
    win.reload();
  };
  if (!st?.supported) return null;
  return (
    <Card>
      <Card.Header><Card.Title>{S.program}</Card.Title></Card.Header>
      <Card.Content className="flex flex-col gap-4">
        <SwitchField label={S.autostart} help={S.autostartHelp} isSelected={st.autostart} onChange={(v) => void set({ autostart: v })} />
        <SwitchField label={S.toTray} help={S.toTrayHelp} isSelected={!st.closeExits} onChange={(v) => void set({ closeExits: !v })} />
        <p className="text-xs text-[var(--muted)]">{S.awake}</p>
      </Card.Content>
    </Card>
  );
}

function PasswordCard() {
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const change = async () => {
    setBusy(true);
    setError("");
    try {
      await api.password(current, next);
      setCurrent("");
      setNext("");
      toast.success(S.changed);
    } catch (e) {
      const status = e instanceof BoothError ? e.status : 0;
      if (status === 403) setError(S.wrong);
      else if (status === 429) setError(S.wait);
      else toast.danger(B.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  return (
    <Card>
      <Card.Header>
        <Card.Title>{S.password}</Card.Title>
        <Card.Description>{S.passwordHelp}</Card.Description>
      </Card.Header>
      <Card.Content>
        <form className="flex max-w-sm flex-col gap-3" onSubmit={(e) => { e.preventDefault(); void change(); }}>
          <TextField type="password" value={current} onChange={setCurrent} validationBehavior="aria" isInvalid={!!error}>
            <Label>{S.current}</Label>
            <Input autoComplete="current-password" data-testid="booth-password-current" />
            <FieldError>{error}</FieldError>
          </TextField>
          <TextField type="password" value={next} onChange={setNext}>
            <Label>{S.next}</Label>
            <Input autoComplete="new-password" data-testid="booth-password-next" />
            <Description>{S.nextHelp}</Description>
          </TextField>
          <Button type="submit" variant="primary" isPending={busy} isDisabled={!current || next.length < 8} className="self-start" data-testid="booth-password-change">{S.change}</Button>
        </form>
      </Card.Content>
    </Card>
  );
}
