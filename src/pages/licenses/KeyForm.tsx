import { useState } from "react";
import { Button, Input, Label, TextField, toast, useOverlayState } from "@heroui/react";
import { Trash2 } from "lucide-react";
import { SwitchField } from "../../components/SwitchField";
import { fmt, t } from "../../i18n/es";
import { Confirm, errorText } from "../radio/common";

const T = t.licenses;

/** The other product of this server, when it has no license yet: the same key may serve both. */
export interface AlsoIn { name: string; save: (key: string) => Promise<unknown> }

/** Writes, changes or removes a license key: the same for every product. The key is never shown again. */
export function KeyForm({ has, also, removeText, testId, onSave, onRemove, onDone }: {
  has: boolean; also?: AlsoIn; removeText: string; testId: string;
  onSave: (key: string) => Promise<unknown>; onRemove: () => Promise<unknown>; onDone: () => void;
}) {
  const [key, setKey] = useState("");
  const [both, setBoth] = useState(false);
  const [busy, setBusy] = useState(false);
  const del = useOverlayState();
  const run = async (f: () => Promise<unknown>, ok: string) => {
    setBusy(true);
    try {
      await f();
      toast.success(ok);
      setKey("");
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    }
    setBusy(false);
    onDone();
  };
  const save = () => run(async () => {
    await onSave(key);
    if (both && also) await also.save(key).catch((e: unknown) => toast.danger(fmt(T.alsoFailed, { name: also.name }), { description: errorText(e) }));
  }, T.saved);
  return (
    <form className="flex flex-col gap-3" onSubmit={(e) => { e.preventDefault(); if (key.length >= 8 && !busy) void save(); }}>
      <div className="flex flex-wrap items-end gap-2">
        <TextField value={key} onChange={(v) => setKey(v.replace(/\s/g, ""))} className="min-w-0 flex-1 basis-60">
          <Label>{has ? T.replace : T.key}</Label>
          <Input fullWidth type="password" placeholder={T.keyPlaceholder} autoCapitalize="none" autoComplete="off" autoCorrect="off" spellCheck={false}
            className="font-mono" data-testid={`${testId}-key`} />
        </TextField>
        <Button type="submit" variant="primary" isPending={busy} isDisabled={key.length < 8} data-testid={`${testId}-save`}>{T.save}</Button>
      </div>
      {also ? <SwitchField label={fmt(T.also, { name: also.name })} help={fmt(T.alsoHelp, { name: also.name })} isSelected={both} onChange={setBoth} /> : null}
      {has ? (
        <Button variant="ghost" className="self-start" isDisabled={busy} onPress={del.open} data-testid={`${testId}-remove`}><Trash2 size={16} aria-hidden /> {T.remove}</Button>
      ) : null}
      <Confirm state={del} title={`¿${T.remove}?`} body={removeText} action={T.remove} onConfirm={() => void run(onRemove, T.removed)} />
    </form>
  );
}
