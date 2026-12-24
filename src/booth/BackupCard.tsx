import { useRef, useState } from "react";
import { Button, Card, toast } from "@heroui/react";
import { Download, Upload } from "lucide-react";
import { api, BACKUP_URL, BoothError } from "./api";
import { ConfirmRemove } from "./ConfirmRemove";
import { B, errorText, fmt } from "./common";

const K = B.backup;

/** One file with the booth's settings: to keep, or to set up another computer. */
export function BackupCard({ onRestored }: { onRestored: () => void }) {
  const input = useRef<HTMLInputElement>(null);
  const [chosen, setChosen] = useState<File | null>(null);
  const [busy, setBusy] = useState(false);
  const restore = async (file: File) => {
    setBusy(true);
    try {
      const { before } = await api.restore(await file.text());
      toast.success(K.restored, { description: fmt(K.before, { file: before }) });
      onRestored();
    } catch (e) {
      const onAir = e instanceof BoothError && e.status === 409;
      toast.danger(K.failed, { description: onAir ? K.onAir : /not a copy/.test(String(e)) ? K.notCopy : errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  return (
    <Card data-testid="booth-backup">
      <Card.Header>
        <Card.Title>{K.title}</Card.Title>
        <Card.Description>{K.help}</Card.Description>
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        <p className="text-sm">{K.secret}</p>
        <div className="flex flex-wrap gap-2">
          <Button variant="secondary" onPress={() => { window.location.href = BACKUP_URL; }} data-testid="booth-backup-save"><Download size={14} aria-hidden />{K.save}</Button>
          {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
          <input ref={input} type="file" accept=".json,application/json" className="hidden" data-testid="booth-backup-file"
            onChange={(e) => { setChosen(e.target.files?.[0] ?? null); e.target.value = ""; }} />
          <Button variant="secondary" isPending={busy} onPress={() => input.current?.click()} data-testid="booth-backup-restore"><Upload size={14} aria-hidden />{K.restore}</Button>
        </div>
        <p className="text-xs text-[var(--muted)]">{K.left}</p>
      </Card.Content>
      {chosen ? (
        <ConfirmRemove title={K.confirmTitle} text={fmt(K.confirm, { name: chosen.name })} action={K.confirmAction}
          onConfirm={() => void restore(chosen)} onClose={() => setChosen(null)} />
      ) : null}
    </Card>
  );
}
