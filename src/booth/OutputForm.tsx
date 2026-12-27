import { useState } from "react";
import { Button, Card, Chip, Input, Label, ListBox, Select, TextField, ToggleButton, ToggleButtonGroup } from "@heroui/react";
import { api, defaultMetaPort, defaultPort, nameInAddress, parseTarget, targetUrl, type Codec, type Output, type ProbeResult, type Target } from "./api";
import { B, errorText, fmt } from "./common";
import { ProbeView } from "./ProbeView";
import { More } from "../components/More";
import { SwitchField } from "../components/SwitchField";

const F = B.outputs;

const KBPS = [32, 48, 64, 96, 128, 160, 192, 256, 320];

/** Adds or edits an output: the address the server's panel gives, pasted, which fills everything; or its server in plain
 * fields, folded for a new one. Then the quality, and a test of the way without going on the air. */
export function OutputForm({ initial, onSave, onCancel }: { initial: Output; onSave: (o: Output) => void; onCancel: () => void }) {
  const [o, setO] = useState<Output>(initial);
  const [t, setT] = useState<Target>(parseTarget(initial.url) ?? { protocol: "srt", host: "", port: defaultPort.srt, mount: "", password: "" });
  const [paste, setPaste] = useState("");
  const [testing, setTesting] = useState(false);
  const [result, setResult] = useState<ProbeResult | null>(null);
  const [testError, setTestError] = useState("");
  const forget = () => { setResult(null); setTestError(""); };
  const change = (p: Partial<Target>) => {
    forget();
    setT((v) => {
      const next = { ...v, ...p };
      if (p.protocol && v.port === defaultPort[v.protocol]) next.port = defaultPort[p.protocol];
      return next;
    });
  };
  const read = parseTarget(paste);
  const whole = !!read && !!read.mount && !!read.password;
  const pasteError = !paste.trim() || whole ? "" : read ? F.noPassword : F.badAddress;
  // Pasting is enough: an address that has everything fills the fields.
  const onPaste = (v: string) => {
    setPaste(v);
    const p = parseTarget(v);
    if (!p?.mount || !p.password) return;
    forget();
    setT(p);
    const name = nameInAddress(v);
    if (name) setO((x) => ({ ...x, name }));
  };
  const srt = t.protocol === "srt";
  const codecs: Codec[] = srt ? ["aac", "mp3"] : ["aac", "mp3", "opus"];
  const codec = srt && o.codec === "opus" ? "aac" : o.codec;
  const ready = t.host.trim() !== "" && t.mount.trim() !== "" && t.password !== "";
  const output = (): Output => ({ ...o, codec, url: targetUrl(t), name: o.name?.trim() || undefined });
  const save = () => onSave(output());
  const test = async () => {
    forget();
    setTesting(true);
    try {
      setResult(await api.probe(output(), false));
    } catch (e) {
      setTestError(errorText(e));
    } finally {
      setTesting(false);
    }
  };
  return (
    <Card data-testid="booth-output-form">
      <Card.Content>
        <form className="flex flex-col gap-4" onSubmit={(e) => { e.preventDefault(); if (ready) save(); }}>
          <TextField value={paste} onChange={onPaste} validationBehavior="aria" isInvalid={!!pasteError}>
            <Label>{F.paste}</Label>
            <Input placeholder={F.pastePlaceholder} spellCheck={false} autoCapitalize="none" autoComplete="off" data-testid="booth-output-paste" />
          </TextField>
          {pasteError ? <p role="alert" className="text-sm text-[var(--danger)]">{pasteError}</p>
            : whole ? <p role="status" className="flex flex-wrap items-center gap-2 text-sm"><Chip size="sm" color="success">{F.filled}</Chip><span className="min-w-0 break-all">{fmt(F.filledWith, { host: t.host, mount: t.mount })}</span></p>
            : <p className="text-xs text-[var(--muted)]">{F.pasteHelp}</p>}
          <TextField value={o.name ?? ""} onChange={(v) => setO({ ...o, name: v })}>
            <Label>{F.name}</Label>
            <Input placeholder={F.namePlaceholder} data-testid="booth-output-name" />
          </TextField>
          <More title={F.byHand} testId="booth-output-by-hand" open={!!initial.url}>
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
            {srt ? (
              <div className="flex flex-wrap items-end gap-3">
                <TextField value={t.meta ?? defaultMetaPort} onChange={(v) => change({ meta: v.replace(/\D/g, "") })} className="w-56">
                  <Label>{F.meta}</Label>
                  <Input inputMode="numeric" data-testid="booth-output-meta" />
                </TextField>
                <p className="min-w-0 flex-1 basis-60 text-xs text-[var(--muted)]">{F.metaHelp} {F.srtNoOpus}</p>
              </div>
            ) : null}
          </More>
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
          {testError ? <p role="alert" className="text-sm text-[var(--danger)]">{testError}</p> : null}
          {result ? <ProbeView r={result} srt={srt} /> : null}
          <div className="flex flex-wrap justify-end gap-2">
            <Button variant="secondary" className="max-sm:w-full sm:mr-auto" isDisabled={!ready} isPending={testing} onPress={() => void test()} data-testid="booth-output-test">{testing ? B.network.testing : B.network.test}</Button>
            <Button variant="ghost" onPress={onCancel}>{B.cancel}</Button>
            <Button type="submit" variant="primary" isDisabled={!ready} data-testid="booth-output-save">{B.save}</Button>
          </div>
        </form>
      </Card.Content>
    </Card>
  );
}
