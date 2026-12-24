import { useState } from "react";
import { Button, Card, Description, FieldError, Input, Label, TextField, toast } from "@heroui/react";
import { api, BoothError, type UpdateView, type WindowView } from "./api";
import { B, errorText, useCanSave, usePoll } from "./common";
import { BackupCard } from "./BackupCard";
import { RemoteCard } from "./RemoteCard";
import { UpdateCard } from "./UpdateCard";
import { SwitchField } from "../components/SwitchField";
import { PageTabs, usePageTab } from "./PageTabs";
import { boothAuto } from "../i18n/es/boothAuto";

const S = B.settings;
const T = boothAuto.tabs.settings;

type Props = { cloud: boolean; update: { data: UpdateView | null; reload: () => void }; onRestored: () => void };

/** The program itself: its window on this computer or the cloud booth's password, its version and its copies. */
export function SettingsPage({ cloud, update, onRestored }: Props) {
  const canSave = useCanSave();
  const win = usePoll(api.window, 0);
  const [tab, setTab] = usePageTab<keyof typeof T>("settings");
  return (
    <div className="flex flex-col gap-4">
      <header>
        <h1 className="text-2xl font-black">{S.title}</h1>
        <p className="text-sm text-[var(--muted)]">{S.help}</p>
      </header>
      <PageTabs page="settings" label={S.title} tab={tab} onTab={setTab} tabs={[
        ...(cloud ? [{ id: "password" as const, label: T.password, content: <PasswordCard /> }] : []),
        ...(!cloud && win.data?.supported ? [{ id: "program" as const, label: T.program, content: <ProgramCard st={win.data} reload={win.reload} /> }] : []),
        { id: "remote", label: T.remote, content: <RemoteCard /> },
        ...(update.data ? [{ id: "update" as const, label: T.update, mark: !!update.data.latest, content: <UpdateCard update={update.data} reload={update.reload} /> }] : []),
        ...(canSave ? [{ id: "backup" as const, label: T.backup, content: <BackupCard onRestored={onRestored} /> }] : []),
      ]} />
    </div>
  );
}

function ProgramCard({ st, reload }: { st: WindowView; reload: () => void }) {
  const set = async (p: Partial<WindowView>) => {
    try {
      await api.setWindow({ ...st, ...p });
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    }
    reload();
  };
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
