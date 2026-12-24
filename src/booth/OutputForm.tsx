import { useState } from "react";
import { Button, Card, Input, Label, ListBox, Select, TextField, ToggleButton, ToggleButtonGroup } from "@heroui/react";
import { defaultMetaPort, defaultPort, parseTarget, targetUrl, type Codec, type Output, type Target } from "./api";
import { B } from "./common";
import { SwitchField } from "../components/SwitchField";

const F = B.outputs;

const KBPS = [32, 48, 64, 96, 128, 160, 192, 256, 320];

/** Adds or edits an output: its server in plain fields (or a pasted address), the codec and the bitrate. */
export function OutputForm({ initial, onSave, onCancel }: { initial: Output; onSave: (o: Output) => void; onCancel: () => void }) {
  const [o, setO] = useState<Output>(initial);
  const [t, setT] = useState<Target>(parseTarget(initial.url) ?? { protocol: "srt", host: "", port: defaultPort.srt, mount: "", password: "" });
  const [paste, setPaste] = useState("");
  const [pasteError, setPasteError] = useState(false);
  const change = (p: Partial<Target>) => setT((v) => {
    const next = { ...v, ...p };
    if (p.protocol && v.port === defaultPort[v.protocol]) next.port = defaultPort[p.protocol];
    return next;
  });
  const srt = t.protocol === "srt";
  const codecs: Codec[] = srt ? ["aac", "mp3"] : ["aac", "mp3", "opus"];
  const codec = srt && o.codec === "opus" ? "aac" : o.codec;
  const ready = t.host.trim() !== "" && t.mount.trim() !== "" && t.password !== "";
  const save = () => onSave({ ...o, codec, url: targetUrl(t), name: o.name?.trim() || undefined });
  return (
    <Card data-testid="booth-output-form">
      <Card.Content>
        <form className="flex flex-col gap-4" onSubmit={(e) => { e.preventDefault(); if (ready) save(); }}>
          <TextField value={o.name ?? ""} onChange={(v) => setO({ ...o, name: v })}>
            <Label>{F.name}</Label>
            <Input placeholder={F.namePlaceholder} data-testid="booth-output-name" />
          </TextField>
          <div className="flex flex-col gap-1.5">
            <Label>{F.protocol}</Label>
            <ToggleButtonGroup selectionMode="single" disallowEmptySelection selectedKeys={[t.protocol]}
              onSelectionChange={(k) => { const v = [...k][0]; if (v) change({ protocol: v as Target["protocol"] }); }} className="flex-wrap">
              <ToggleButton id="srt">{F.srt}</ToggleButton>
              <ToggleButton id="icecast">{F.icecast}</ToggleButton>
              <ToggleButton id="icecasts">{F.icecasts}</ToggleButton>
            </ToggleButtonGroup>
          </div>
          <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_8rem]">
            <TextField value={t.host} onChange={(v) => change({ host: v })} isRequired>
              <Label>{F.host}</Label>
              <Input placeholder={F.hostPlaceholder} autoCapitalize="none" spellCheck={false} data-testid="booth-output-host" />
            </TextField>
            <TextField value={t.port} onChange={(v) => change({ port: v.replace(/\D/g, "") })}>
              <Label>{F.port}</Label>
              <Input inputMode="numeric" />
            </TextField>
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <TextField value={t.mount} onChange={(v) => change({ mount: v.replace(/[\s:]/g, "") })} isRequired>
              <Label>{F.mount}</Label>
              <Input autoCapitalize="none" spellCheck={false} data-testid="booth-output-mount" />
            </TextField>
            <TextField type="password" value={t.password} onChange={(v) => change({ password: v })} isRequired>
              <Label>{F.password}</Label>
              <Input autoComplete="off" data-testid="booth-output-password" />
            </TextField>
          </div>
          <div className="flex flex-wrap items-end gap-3">
            <div className="flex flex-col gap-1.5">
              <Label>{F.codec}</Label>
              <ToggleButtonGroup selectionMode="single" disallowEmptySelection selectedKeys={[codec]}
                onSelectionChange={(k) => { const v = [...k][0]; if (v) setO({ ...o, codec: v as Codec }); }}>
                {codecs.map((c) => <ToggleButton key={c} id={c}>{c.toUpperCase()}</ToggleButton>)}
              </ToggleButtonGroup>
            </div>
            <Select selectedKey={String(o.kbps)} onSelectionChange={(k) => k !== null && setO({ ...o, kbps: Number(k) })} className="flex w-32 flex-col gap-1.5">
              <Label>{F.kbps}</Label>
              <Select.Trigger><Select.Value /><Select.Indicator /></Select.Trigger>
              <Select.Popover>
                <ListBox>{KBPS.map((k) => <ListBox.Item key={k} id={String(k)} textValue={String(k)}>{k}</ListBox.Item>)}</ListBox>
              </Select.Popover>
            </Select>
            <SwitchField label={F.mono} isSelected={!!o.mono} onChange={(v) => setO({ ...o, mono: v })} className="min-w-44" />
            <SwitchField label={F.enabled} isSelected={!o.disabled} onChange={(v) => setO({ ...o, disabled: !v })} className="min-w-44" />
          </div>
          {srt ? (
            <div className="flex flex-wrap items-end gap-3">
              <TextField value={t.meta ?? defaultMetaPort} onChange={(v) => change({ meta: v.replace(/\D/g, "") })} className="w-56">
                <Label>{F.meta}</Label>
                <Input inputMode="numeric" data-testid="booth-output-meta" />
              </TextField>
              <p className="min-w-0 flex-1 basis-60 text-xs text-[var(--muted)]">{F.metaHelp} {F.srtNoOpus}</p>
            </div>
          ) : null}
          <div className="flex flex-wrap items-end gap-2 border-t border-[var(--border)] pt-3">
            <TextField value={paste} onChange={(v) => { setPaste(v); setPasteError(false); }} validationBehavior="aria" isInvalid={pasteError} className="min-w-0 flex-1 basis-72">
              <Label className="text-xs">{F.paste}</Label>
              <Input placeholder={F.pasteHelp} spellCheck={false} autoCapitalize="none" />
            </TextField>
            <Button variant="ghost" isDisabled={!paste.trim()} onPress={() => {
              const p = parseTarget(paste);
              if (!p) { setPasteError(true); return; }
              setT(p);
              setPaste("");
            }}>{F.paste}</Button>
          </div>
          {pasteError ? <p className="text-xs text-[var(--danger)]">{F.badAddress}</p> : null}
          <div className="flex flex-wrap justify-end gap-2">
            <Button variant="ghost" onPress={onCancel}>{B.cancel}</Button>
            <Button type="submit" variant="primary" isDisabled={!ready} data-testid="booth-output-save">{B.save}</Button>
          </div>
        </form>
      </Card.Content>
    </Card>
  );
}
