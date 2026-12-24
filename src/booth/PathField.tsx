import { Button, Input, Label, TextField } from "@heroui/react";
import { FolderOpen } from "lucide-react";
import { boothAuto } from "../i18n/es/boothAuto";

type Props = { label: string; value: string; onChange: (path: string) => void; folder?: boolean; testId?: string };

/** The path of an audio file, a list or a folder: typed, or chosen in the window's dialog where there is one. */
export function PathField({ label, value, onChange, folder, testId }: Props) {
  const pick = folder ? window.cabinaPickFolder && (() => window.cabinaPickFolder!()) : window.cabinaPickAudio && (() => window.cabinaPickAudio!(value));
  const browse = async () => {
    const chosen = await pick?.();
    if (chosen) onChange(chosen);
  };
  return (
    <div className="flex w-full min-w-0 flex-wrap items-end gap-2">
      <TextField value={value} onChange={onChange} className="min-w-0 flex-1 basis-48">
        <Label className="text-xs">{label}</Label>
        <Input spellCheck={false} data-testid={testId} />
      </TextField>
      {pick ? <Button variant="secondary" onPress={() => void browse()}><FolderOpen size={14} aria-hidden />{boothAuto.carts.browse}</Button> : null}
    </div>
  );
}
