import { useEffect, useRef, useState, type FormEvent } from "react";
import { Alert, Button, FieldError, Form, Input, Label, ListBox, Select, TextField, type UseOverlayStateReturn } from "@heroui/react";
import { ArrowDown, ArrowUp, Plus, Trash2 } from "lucide-react";
import { AgentError } from "../core/agent/api";
import {
  EMPTY_INPUT, EMPTY_SERVICE_FORM, formToService, hasConstantRate, hasErrors, hasLanguage, MAX_INPUTS, MAX_OUTPUTS, moveRow, serviceToForm, SLATE_TEXT_MAX, SLATE_TITLE_MAX, structureFromProgram, structureMatches, validateServiceForm,
  type ServiceForm, type ServiceFormErrorCode, type ServiceFormErrors,
} from "../core/agent/form";
import type { AgentProgram, AgentService, AgentStatus, SoftcamServerPublic, StreamKind } from "../core/agent/types";
import { languageLabel } from "../core/agent/languages";
import { useActiveAgent } from "../hooks/useAgentClient";
import { fmt, t } from "../i18n/es";
import { useHelp } from "../store/help";
import { FormTabs, type FormTab } from "./FormTabs";
import { SwitchField, WhyDisabled } from "./SwitchField";
import { ResponsiveOverlay } from "./ResponsiveOverlay";
import { SlateBackgroundPicker, SlatePreview } from "./SlateBackgroundPicker";
import { SlatePicture } from "./SlatePicture";
import { InputAdvanced } from "./InputAdvanced";
import { AddressOptionsButton } from "./AddressOptionsOverlay";
import { InputPidsButton } from "./InputPidsOverlay";
import { useHasModule } from "../store/agentInfo";
import { AddressField } from "./AddressField";
import { LanguageSelect } from "./LanguageSelect";

const FORM_ID = "service-form";
const KINDS: StreamKind[] = ["video", "audio", "subtitle", "data"];
const KIND_LABEL: Record<StreamKind, string> = {
  video: t.services.video, audio: t.services.audio, subtitle: t.services.subtitles, data: t.services.data,
};

const pickStructure = (f: ServiceForm) => ({ serviceId: f.serviceId, pmtPid: f.pmtPid, streams: f.streams });

/** Which sections of the form hold a problem. */
function sectionProblems(e: ServiceFormErrors) {
  return {
    inputs: e.general === "inputs-required" || e.inputs.some((i) => i.url || i.timeoutSec || i.map || i.live),
    backup: !!e.returnDelaySec || !!e.bufferSec,
    slate: !!e.slateTitle || !!e.slateText || !!e.slateAfterSec || !!e.slate,
    structure: !!e.serviceId || !!e.pmtPid || !!e.cbrKbps || e.general === "streams-required" || e.streams.some((i) => i.pid || i.lang || i.outLang),
    outputs: e.outputs.some((i) => i.url),
  };
}

const message = (code: ServiceFormErrorCode | undefined) => (code ? t.services.errors[code] : undefined);

interface ServiceEditorProps {
  state: UseOverlayStateReturn;
  /** Service being edited, or undefined to create one. */
  service?: AgentService;
  /** Live status of that service, to show the language each source brings. */
  status?: AgentStatus;
  /** Channel numbers other services use, with their names, so a repeated number is caught while typing. */
  takenNumbers?: Record<number, string>;
  /** Program the running service reads on its first input; offers to copy it when the output differs. */
  program?: AgentProgram;
  /** Sends the service to the agent; rejects with the agent's error. */
  onSave: (service: ReturnType<typeof formToService>) => Promise<void>;
}

export function ServiceEditor(props: ServiceEditorProps) {
  // Mounted only while open so every open starts from fresh fields.
  return props.state.isOpen ? <EditorBody key={props.service?.id ?? "new"} {...props} /> : null;
}

/** "programa 101 · PMT 1331 · video 1332 · audio 1333 spa" */
function programSummary(p: AgentProgram): string {
  const kind = { video: t.services.video, audio: t.services.audio, subtitle: t.services.subtitles, data: t.services.data };
  return [
    fmt(t.services.form.probeProgram, { n: p.number }),
    `PMT ${p.pmtPid}`,
    ...p.streams.map((st) => `${kind[st.kind].toLowerCase()} ${st.pid}${st.lang ? ` ${st.lang}` : ""}`),
  ].join(" · ");
}

type Probe = { state: "running" } | { state: "done"; text: string; note?: string } | { state: "failed"; text: string };


/**
 * The language a source brings for each output PID: a code, null when it brings none, absent when unknown (the
 * service is stopped, or nothing feeds that PID).
 */
type SourceLangs = Record<string, string | null>;

/** What the input on air brings, from the live mapping. */
function activeSourceLangs(status: AgentStatus | undefined): SourceLangs {
  const out: SourceLangs = {};
  if (status?.state !== "running") return out;
  for (const m of status.mapping) if (m.inPid !== undefined) out[String(m.outPid)] = m.srcLang ?? null;
  return out;
}

/** What one saved input brings (by its address, so reordering the form does not mix them up). */
function inputSourceLangs(status: AgentStatus | undefined, service: AgentService | undefined, url: string): SourceLangs {
  const out: SourceLangs = {};
  const index = service?.inputs.findIndex((i) => i.url === url.trim()) ?? -1;
  const st = index >= 0 ? status?.inputs[index] : undefined;
  if (!st?.program || !st.compat?.map) return out;
  for (const link of st.compat.map) {
    const stream = st.program.streams.find((s) => s.pid === link.inPid);
    if (stream) out[String(link.outPid)] = stream.lang ?? null;
  }
  return out;
}


function EditorBody({ state, service, program, status, takenNumbers, onSave }: ServiceEditorProps) {
  const [form, setForm] = useState<ServiceForm>(() => (service ? serviceToForm(service) : structuredClone(EMPTY_SERVICE_FORM)));
  const [shown, setShown] = useState(false);
  const [saving, setSaving] = useState(false);
  const [tab, setTab] = useState("inputs");
  const [serverError, setServerError] = useState<string | null>(null);
  const { client } = useActiveAgent();
  const [cams, setCams] = useState<SoftcamServerPublic[]>([]);
  // Descrambling is a module: an edition without it has no card servers to ask.
  const canDescramble = useHasModule("descramble");
  useEffect(() => {
    // Only administrators can read the card servers; for anyone else the list stays empty and every server is used.
    if (!client || !canDescramble) return;
    let live = true;
    client.softcam().then((r) => live && setCams(r.servers)).catch(() => undefined);
    return () => { live = false; };
  }, [client, canDescramble]);
  const errors = validateServiceForm(form, takenNumbers);
  const activeSources = activeSourceLangs(status);
  const visible = shown ? errors : { inputs: [], outputs: [], streams: [] };
  /** The waiting screen is this channel's own uploaded picture. */
  const ownPicture = form.slateMode === "on" && form.slateBackground === "image";

  const patch = (changes: Partial<ServiceForm>) => setForm((f) => ({ ...f, ...changes }));

  // A new channel copies the structure of its first input once its address is written: one read of a few seconds,
  // started when the field is left, and only while the structure is still the default or the last one copied.
  const [probe, setProbe] = useState<Probe | null>(null);
  const probed = useRef({ url: "", structure: JSON.stringify(pickStructure(EMPTY_SERVICE_FORM)) });
  const alive = useRef(true);
  useEffect(() => () => { alive.current = false; }, []);
  const detect = (url: string) => {
    url = url.trim();
    if (service || !client || form.passthrough || !url || url === probed.current.url) return;
    if (JSON.stringify(pickStructure(form)) !== probed.current.structure) return; // edited by hand: leave it
    probed.current.url = url;
    setProbe({ state: "running" });
    client.probe(url).then(
      (r) => {
        if (!alive.current || probed.current.url !== url) return;
        const next = structureFromProgram(r.program);
        probed.current.structure = JSON.stringify(next);
        setForm((f) => ({ ...f, ...next }));
        const many = (r.programs?.length ?? 0) > 1;
        setProbe({
          state: "done",
          text: programSummary(r.program),
          note: many ? fmt(t.services.form.probeMany, { n: r.programs?.length ?? 0, p: r.program.number }) : undefined,
        });
      },
      (e: unknown) => {
        if (!alive.current || probed.current.url !== url) return;
        probed.current.url = ""; // a later blur may try again
        setProbe({ state: "failed", text: (e instanceof AgentError && e.detail) || String(e) });
      },
    );
  };
  const offerProgram = service && program && !form.passthrough && !structureMatches(form, program) ? program : null;
  const updateAt = <K extends "inputs" | "outputs" | "streams">(key: K, index: number, changes: Partial<ServiceForm[K][number]>) =>
    setForm((f) => ({ ...f, [key]: f[key].map((row, i) => (i === index ? { ...row, ...changes } : row)) }));
  // The input open below the list. It follows an input that moves, and stays on a valid row when one is removed.
  const [current, setCurrent] = useState(0);
  const moveInput = (index: number, step: -1 | 1) => {
    setForm((f) => ({ ...f, inputs: moveRow(f.inputs, index, step) }));
    const to = index + step;
    if (to >= 0 && to < form.inputs.length) setCurrent((c) => (c === index ? to : c === to ? index : c));
  };
  const addInput = () => {
    setCurrent(form.inputs.length);
    patch({ inputs: [...form.inputs, { ...EMPTY_INPUT }] });
  };
  const removeInput = (index: number) => {
    removeAt("inputs", index);
    setCurrent((c) => (c > index || c === form.inputs.length - 1 ? Math.max(0, c - 1) : c));
  };
  const removeAt = (key: "inputs" | "outputs" | "streams", index: number) =>
    setForm((f) => ({ ...f, [key]: f[key].filter((_, i) => i !== index) }));

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setShown(true);
    if (hasErrors(errors)) {
      // The problem may be in a section that is not on screen: take the person to it.
      const flags = sectionProblems(errors);
      if (!errors.name) setTab((Object.keys(flags) as Array<keyof typeof flags>).find((k) => flags[k]) ?? tab);
      const badInput = errors.inputs.findIndex((e) => Object.values(e).some(Boolean));
      if (badInput >= 0) setCurrent(badInput);
      return;
    }
    setSaving(true);
    setServerError(null);
    try {
      await onSave(formToService(form));
      state.close();
    } catch (error) {
      setServerError(error instanceof AgentError ? (error.detail ?? error.message) : t.services.failed);
      setSaving(false);
    }
  };

  const footer = (
    <Button variant="primary" type="submit" form={FORM_ID} isPending={saving}>
      {t.services.form.save}
    </Button>
  );

  const problems = sectionProblems(visible);
  const tabs: FormTab[] = [
    { id: "inputs", label: t.services.form.tabs.inputs, invalid: problems.inputs, content: (<>
        <fieldset className="flex min-w-0 flex-col gap-2">
          <legend className="text-sm font-medium">{t.services.form.inputsTitle}</legend>
          <p className="text-xs text-[var(--muted)]">{t.services.form.inputsHelp} <button type="button" onClick={() => useHelp.getState().show("input")} className="ml-1 font-medium text-[var(--accent)] underline">{t.help.open}</button></p>
          {/* One compact row per input (order, address, state); only the selected one is open below. */}
          <ol className="flex flex-col gap-1.5" aria-label={t.services.form.inputsTitle} data-testid="input-list">
            {form.inputs.map((input, i) => {
              const bad = Object.values(visible.inputs[i] ?? {}).some(Boolean);
              const selected = i === current;
              return (
                <li key={i} data-testid={`input-row-${i}`} className={`flex items-center gap-1 rounded-xl border px-1 py-1 ${selected ? "border-[var(--accent)] bg-[var(--surface-secondary)]" : "border-[var(--border)]"}`}>
                  <button
                    type="button" onClick={() => setCurrent(i)} aria-current={selected ? "true" : undefined}
                    className="flex min-w-0 flex-1 items-center gap-2 rounded-lg px-2 py-1.5 text-left"
                  >
                    <span className={`shrink-0 rounded-md px-1.5 py-0.5 text-[11px] font-semibold uppercase tracking-wider ${i === 0 ? "bg-[var(--accent)] text-[var(--accent-foreground)]" : "bg-[var(--surface-tertiary,var(--surface-secondary))] text-[var(--muted)]"}`}>
                      {i === 0 ? t.services.form.primary : fmt(t.services.form.backupN, { n: i })}
                    </span>
                    <span className={`min-w-0 flex-1 truncate font-mono text-xs ${input.url.trim() ? "" : "text-[var(--muted)]"}`} data-testid={`input-url-${i}`}>
                      {input.url.trim() || t.services.form.noAddress}
                    </span>
                    {input.liveEnabled ? <span className="shrink-0 text-[11px] text-[var(--muted)]">{t.services.live.open}</span> : null}
                    {bad ? <span role="img" aria-label={t.common.needsAttention} className="size-2 shrink-0 rounded-full bg-[var(--danger)]" /> : null}
                  </button>
                  <Button isIconOnly size="sm" variant="ghost" aria-label={t.services.form.moveUp} onPress={() => moveInput(i, -1)} isDisabled={i === 0}>
                    <ArrowUp size={14} aria-hidden />
                  </Button>
                  <Button isIconOnly size="sm" variant="ghost" aria-label={t.services.form.moveDown} onPress={() => moveInput(i, 1)} isDisabled={i === form.inputs.length - 1}>
                    <ArrowDown size={14} aria-hidden />
                  </Button>
                  <Button isIconOnly size="sm" variant="ghost" aria-label={t.services.form.removeRow} onPress={() => removeInput(i)} isDisabled={form.inputs.length === 1}>
                    <Trash2 size={14} aria-hidden />
                  </Button>
                </li>
              );
            })}
          </ol>
          <div>
            <Button size="sm" variant="tertiary" isDisabled={form.inputs.length >= MAX_INPUTS} onPress={addInput}>
              <Plus size={14} aria-hidden />
              {t.services.form.addInput}
            </Button>
            <WhyDisabled reason={form.inputs.length >= MAX_INPUTS ? fmt(t.services.form.maxInputs, { n: MAX_INPUTS }) : null} className="mt-1" />
          </div>
          {(() => {
            const i = current;
            const input = form.inputs[i];
            if (!input) return null;
            return (
              <div key={i} className="flex flex-col gap-3 rounded-xl border border-[var(--border)] bg-[var(--surface-secondary)] p-3" data-testid="input-detail">
                <span className="text-sm font-semibold">
                  {i === 0 ? t.services.form.primary : fmt(t.services.form.backupN, { n: i })}
                </span>
                <AddressField
                  role="input" n={i + 1} value={input.url} onChange={(url) => updateAt("inputs", i, { url })}
                  placeholder="udp://eth0@239.1.1.1:1234" error={message(visible.inputs[i]?.url)}
                  onBlur={i === 0 ? () => detect(input.url) : undefined}
                  aside={(
                    <>
                      <AddressOptionsButton url={input.url} side="input" index={i} onChange={(url) => updateAt("inputs", i, { url })} />
                      <InputPidsButton url={input.url} index={i} onUseStructure={form.passthrough ? undefined : (program) => patch(structureFromProgram(program))} />
                    </>
                  )}
                />
                {/* How long a silent input waits before the next one takes over: a field of its own, with its name. */}
                <TextField className="w-full sm:max-w-xs" value={input.timeoutSec} onChange={(timeoutSec) => updateAt("inputs", i, { timeoutSec })} isInvalid={!!visible.inputs[i]?.timeoutSec}>
                  <Label>{t.services.form.timeoutLabel}</Label>
                  <Input fullWidth inputMode="numeric" placeholder="5" />
                  <p className="text-xs text-[var(--muted)]">{t.services.form.timeoutHelp}</p>
                  <FieldError>{message(visible.inputs[i]?.timeoutSec)}</FieldError>
                </TextField>
                {i === 0 && probe ? (
                  <p className={`text-xs ${probe.state === "failed" ? "text-[var(--warning)]" : "text-[var(--muted)]"}`} role="status" data-testid="probe-status">
                    {probe.state === "running" ? t.services.form.probeRunning
                      : probe.state === "done" ? `${fmt(t.services.form.probeDone, { summary: probe.text })}${probe.note ? ` ${probe.note}` : ""}`
                      : fmt(t.services.form.probeFailed, { error: probe.text })}
                  </p>
                ) : null}
                <InputAdvanced
                  input={input} index={i} outPids={form.streams.map((st) => st.pid).filter((p) => p.trim())}
                  langStreams={form.streams.filter((st) => hasLanguage(st.kind) && st.pid.trim())}
                  sources={inputSourceLangs(status, service, input.url)} passthrough={form.passthrough}
                  mapError={visible.inputs[i]?.map} liveError={visible.inputs[i]?.live} message={message}
                  onChange={(changes) => updateAt("inputs", i, changes)}
                />
              </div>
            );
          })()}
          {visible.general === "inputs-required" ? <p role="alert" className="text-xs text-[var(--danger)]">{message(visible.general)}</p> : null}
        </fieldset>

    </>) },
    { id: "backup", label: t.services.form.tabs.backup, invalid: problems.backup, content: (<>

        <fieldset className="flex min-w-0 flex-col gap-3">
          <legend className="text-sm font-medium">{t.services.form.backup}</legend>
          <Select selectedKey={form.backupMode} onSelectionChange={(key) => patch({ backupMode: key === "manual" ? "manual" : "active" })} aria-label={t.services.form.backup}>
            <Select.Trigger>
              <Select.Value />
              <Select.Indicator />
            </Select.Trigger>
            <Select.Popover>
              <ListBox>
                <ListBox.Item id="active" textValue={t.services.form.backupActive}>{t.services.form.backupActive}</ListBox.Item>
                <ListBox.Item id="manual" textValue={t.services.form.backupManual}>{t.services.form.backupManual}</ListBox.Item>
              </ListBox>
            </Select.Popover>
          </Select>
          {form.backupMode === "active" ? (
            <TextField value={form.returnDelaySec} onChange={(returnDelaySec) => patch({ returnDelaySec })} isInvalid={!!visible.returnDelaySec}>
              <Label>{t.services.form.returnDelay}</Label>
              <Input inputMode="numeric" />
              <FieldError>{message(visible.returnDelaySec)}</FieldError>
            </TextField>
          ) : null}
        </fieldset>

        <fieldset className="flex min-w-0 flex-col gap-2">
          <TextField value={form.bufferSec} onChange={(bufferSec) => patch({ bufferSec })} isInvalid={!!visible.bufferSec}>
            <Label>{t.services.form.buffer}</Label>
            <Input inputMode="numeric" placeholder="0" />
            <FieldError>{message(visible.bufferSec)}</FieldError>
          </TextField>
          <p className="text-xs text-[var(--muted)]">{t.services.form.bufferHelp}</p>
        </fieldset>

        <SwitchField label={t.services.form.quality} help={t.services.form.qualityHelp} isSelected={form.qualityFailover} onChange={(qualityFailover) => patch({ qualityFailover })} />

    </>) },
    { id: "slate", label: t.services.form.tabs.slate, invalid: problems.slate, content: (<>
        <fieldset className="flex min-w-0 flex-col gap-3" data-testid="slate-section">
          <legend className="text-sm font-medium">{t.services.form.slate}</legend>
          <p className="text-xs text-[var(--muted)]">{t.services.form.slateHelp}</p>
          <Select selectedKey={form.slateMode} onSelectionChange={(key) => patch({ slateMode: key === "on" ? "on" : key === "off" ? "off" : "inherit" })} aria-label={t.services.form.slateMode}>
            <Select.Trigger>
              <Select.Value />
              <Select.Indicator />
            </Select.Trigger>
            <Select.Popover>
              <ListBox>
                <ListBox.Item id="inherit" textValue={t.services.form.slateInherit}>{t.services.form.slateInherit}</ListBox.Item>
                <ListBox.Item id="on" textValue={t.services.form.slateOn}>{t.services.form.slateOn}</ListBox.Item>
                <ListBox.Item id="off" textValue={t.services.form.slateOff}>{t.services.form.slateOff}</ListBox.Item>
              </ListBox>
            </Select.Popover>
          </Select>
          {form.slateMode !== "off" ? (
            <TextField value={form.slateTitle} onChange={(slateTitle) => patch({ slateTitle })} isInvalid={!!visible.slateTitle}>
              <Label>{t.services.form.slateTitle}</Label>
              <Input placeholder={form.name.trim() || t.services.form.slateTitlePlaceholder} maxLength={SLATE_TITLE_MAX} />
              <FieldError>{message(visible.slateTitle)}</FieldError>
            </TextField>
          ) : null}
          {form.slateMode === "on" ? (
            <>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <TextField value={form.slateText} onChange={(slateText) => patch({ slateText })} isInvalid={!!visible.slateText}>
                  <Label>{t.services.form.slateText}</Label>
                  <Input placeholder={t.services.form.slateTextPlaceholder} maxLength={SLATE_TEXT_MAX} />
                  <FieldError>{message(visible.slateText)}</FieldError>
                </TextField>
                <TextField value={form.slateAfterSec} onChange={(slateAfterSec) => patch({ slateAfterSec })} isInvalid={!!visible.slateAfterSec}>
                  <Label>{t.services.form.slateAfter}</Label>
                  <Input inputMode="numeric" placeholder={t.services.form.slateAfterPlaceholder} />
                  <FieldError>{message(visible.slateAfterSec)}</FieldError>
                </TextField>
              </div>
              <p className="text-xs text-[var(--muted)]">{t.services.form.slateAfterHelp}</p>
              <SlateBackgroundPicker value={form.slateBackground} onChange={(slateBackground) => patch({ slateBackground })} allowInherit />
              {form.slateBackground === "image" && client ? <SlatePicture client={client} value={form.slateImage} onChange={(slateImage) => patch({ slateImage })} /> : null}
              {form.slateBackground === "image" && form.slateImage ? (
                <SwitchField label={t.slate.showText} help={t.slate.showTextHelp} isSelected={!form.slateHideText} onChange={(show) => patch({ slateHideText: !show })} />
              ) : null}
              {visible.slate ? <p role="alert" className="text-xs text-[var(--danger)]">{message(visible.slate)}</p> : null}
            </>
          ) : null}
          {form.slateMode !== "off" && client && (!ownPicture || form.slateImage) ? (
            <SlatePreview
              client={client}
              title={form.slateTitle.trim() || form.name.trim() || t.slate.previewChannel}
              text={form.slateMode === "on" ? form.slateText.trim() : ""}
              background={form.slateMode === "on" && !ownPicture ? form.slateBackground : ""}
              image={ownPicture ? form.slateImage : undefined}
              hideText={ownPicture && form.slateHideText}
            />
          ) : null}
        </fieldset>

    </>) },
    { id: "structure", label: t.services.form.tabs.structure, invalid: problems.structure, content: (<>
        <fieldset className="flex min-w-0 flex-col gap-3">
          <legend className="text-sm font-medium">{t.services.form.profile}</legend>
          <p className="text-xs text-[var(--muted)]">{t.services.form.profileHelp}</p>
          {offerProgram ? (
            <Alert status="warning" data-testid="structure-differs">
              <Alert.Content>
                <Alert.Description>
                  {fmt(t.services.form.structureDiffers, { summary: programSummary(offerProgram) })} {t.services.form.structureDiffersHelp}
                </Alert.Description>
                <div className="mt-2">
                  <Button size="sm" variant="tertiary" onPress={() => patch(structureFromProgram(offerProgram))}>{t.services.form.structureUseInput}</Button>
                </div>
              </Alert.Content>
            </Alert>
          ) : null}
          <div className="grid grid-cols-2 gap-3">
            <TextField value={form.serviceId} onChange={(serviceId) => patch({ serviceId })} isInvalid={!!visible.serviceId}>
              <Label>{t.services.form.serviceId}</Label>
              <Input inputMode="numeric" />
              <FieldError>{message(visible.serviceId)}</FieldError>
            </TextField>
            <TextField value={form.pmtPid} onChange={(pmtPid) => patch({ pmtPid })} isInvalid={!!visible.pmtPid}>
              <Label>{t.services.form.pmtPid}</Label>
              <Input inputMode="numeric" />
              <FieldError>{message(visible.pmtPid)}</FieldError>
            </TextField>
            <TextField value={form.provider} onChange={(provider) => patch({ provider })}>
              <Label>{t.services.form.provider}</Label>
              <Input />
            </TextField>
            <TextField value={form.lcn} onChange={(lcn) => patch({ lcn })} isInvalid={!!visible.lcn}>
              <Label>{t.services.form.lcn}</Label>
              <Input inputMode="numeric" placeholder={t.services.form.lcnHelp} />
              <FieldError>{message(visible.lcn)}</FieldError>
            </TextField>
            <TextField value={form.cbrAuto ? "" : form.cbrKbps} onChange={(cbrKbps) => patch({ cbrKbps })} isInvalid={!!visible.cbrKbps} isDisabled={form.cbrAuto}>
              <Label>{t.services.form.cbr}</Label>
              <Input inputMode="numeric" placeholder={t.services.form.cbrHelp} />
              <FieldError>{message(visible.cbrKbps)}</FieldError>
            </TextField>
          </div>
          <SwitchField label={t.services.form.cbrAuto} help={t.services.form.cbrAutoHelp} isSelected={form.cbrAuto} onChange={(cbrAuto) => patch({ cbrAuto })} />
          <SwitchField
            label={t.services.form.paceByTimestamps} help={t.services.form.paceByTimestampsHelp}
            isSelected={form.paceByTimestamps && hasConstantRate(form)} onChange={(paceByTimestamps) => patch({ paceByTimestamps })}
            isDisabled={!hasConstantRate(form)} disabledReason={t.services.form.paceByTimestampsNeedsRate}
          />
          <SwitchField label={t.services.form.hideCaptions} help={t.services.form.hideCaptionsHelp} isSelected={form.hideCaptions} onChange={(hideCaptions) => patch({ hideCaptions })} />

          <div className="flex flex-col gap-2">
            <span className="text-sm font-medium">{t.services.form.streams}</span>
            {form.passthrough ? <p role="note" className="text-xs text-[var(--warning)]">{t.services.form.langPassthrough}</p> : null}
            {form.streams.map((stream, i) => {
              const source = activeSources[stream.pid.trim()];
              return (
              <div key={i} className="flex flex-col gap-2 rounded-lg border border-[var(--border)] p-2" data-testid={`stream-row-${i}`}>
                <div className="flex flex-wrap items-start gap-2">
                  <TextField className="w-20" value={stream.pid} onChange={(pid) => updateAt("streams", i, { pid })} isInvalid={!!visible.streams[i]?.pid} aria-label={t.services.form.pid}>
                    <Input inputMode="numeric" placeholder={t.services.form.pid} />
                    <FieldError>{message(visible.streams[i]?.pid)}</FieldError>
                  </TextField>
                  <Select
                    className="w-32" selectedKey={stream.kind} aria-label={t.services.form.kind}
                    onSelectionChange={(key) => {
                      const kind = String(key) as StreamKind;
                      // Video and data carry no language: drop what the row had.
                      updateAt("streams", i, hasLanguage(kind) ? { kind } : { kind, lang: "", outLang: "" });
                    }}
                  >
                    <Select.Trigger>
                      <Select.Value />
                      <Select.Indicator />
                    </Select.Trigger>
                    <Select.Popover>
                      <ListBox>
                        {KINDS.map((kind) => (
                          <ListBox.Item key={kind} id={kind} textValue={KIND_LABEL[kind]}>{KIND_LABEL[kind]}</ListBox.Item>
                        ))}
                      </ListBox>
                    </Select.Popover>
                  </Select>
                  <SwitchField label={t.services.form.fallbackAny} isSelected={stream.fallbackAny} onChange={(fallbackAny) => updateAt("streams", i, { fallbackAny })} />
                  <Button isIconOnly size="sm" variant="ghost" className="ml-auto" aria-label={t.services.form.removeRow} onPress={() => removeAt("streams", i)}>
                    <Trash2 size={14} aria-hidden />
                  </Button>
                </div>
                {hasLanguage(stream.kind) ? (
                  <div className="flex flex-wrap items-start gap-2">
                    <LanguageSelect
                      mode="match" value={stream.lang} onChange={(lang) => updateAt("streams", i, { lang })}
                      label={t.services.form.langMatch} ariaLabel={`${t.services.form.langMatch} ${stream.pid}`}
                      error={message(visible.streams[i]?.lang)} testId={`stream-lang-${i}`}
                    />
                    <LanguageSelect
                      mode="output" value={stream.outLang} onChange={(outLang) => updateAt("streams", i, { outLang })}
                      source={source} fallback={stream.lang.trim().toLowerCase()} label={t.services.form.langOut} ariaLabel={`${t.services.form.langOut} ${stream.pid}`}
                      isDisabled={form.passthrough} error={message(visible.streams[i]?.outLang)} testId={`stream-outlang-${i}`}
                    />
                    {source === null && !stream.outLang && !stream.lang.trim() ? (
                      <p className="basis-full text-xs text-[var(--warning)]" data-testid={`stream-source-${i}`}>{t.services.form.langSourceNone}</p>
                    ) : source ? (
                      <p className="basis-full text-xs text-[var(--muted)]" data-testid={`stream-source-${i}`}>{fmt(t.services.form.langSourceIs, { lang: languageLabel(source) })}</p>
                    ) : null}
                  </div>
                ) : null}
              </div>
              );
            })}
            {visible.general === "streams-required" ? <p role="alert" className="text-xs text-[var(--danger)]">{message(visible.general)}</p> : null}
            <div>
              <Button size="sm" variant="tertiary" onPress={() => patch({ streams: [...form.streams, { pid: "", kind: "audio", lang: "", fallbackAny: false, outLang: "" }] })}>
                <Plus size={14} aria-hidden />
                {t.services.form.addStream}
              </Button>
            </div>
          </div>
        </fieldset>

    </>) },
    { id: "outputs", label: t.services.form.tabs.outputs, invalid: problems.outputs, content: (<>
        <fieldset className="flex flex-col gap-2">
          <legend className="text-sm font-medium">{t.services.form.outputsTitle}</legend>
          <p className="text-xs text-[var(--muted)]">{t.services.form.outputsHelp} <button type="button" onClick={() => useHelp.getState().show("output")} className="ml-1 font-medium text-[var(--accent)] underline">{t.help.open}</button></p>
          {form.outputs.map((output, i) => (
            <div key={i} className="flex items-start gap-2">
              <AddressField
                role="output" n={i + 1} value={output.url} onChange={(url) => updateAt("outputs", i, { url })}
                placeholder="udp://239.2.2.2:1234#ttl=32" error={message(visible.outputs[i]?.url)}
                aside={(
                  <>
                    <AddressOptionsButton url={output.url} side="output" index={i} onChange={(url) => updateAt("outputs", i, { url })} />
                    <Button isIconOnly size="sm" variant="ghost" className="ml-auto" aria-label={t.services.form.removeRow} onPress={() => removeAt("outputs", i)}>
                      <Trash2 size={14} aria-hidden />
                    </Button>
                  </>
                )}
              />
            </div>
          ))}
          {form.outputs.length === 0 ? <p className="text-xs text-[var(--muted)]">{t.services.form.noOutputs}</p> : null}
          <div>
            <Button size="sm" variant="tertiary" isDisabled={form.outputs.length >= MAX_OUTPUTS} onPress={() => patch({ outputs: [...form.outputs, { url: "" }] })}>
              <Plus size={14} aria-hidden />
              {t.services.form.addOutput}
            </Button>
            <WhyDisabled reason={form.outputs.length >= MAX_OUTPUTS ? fmt(t.services.form.maxOutputs, { n: MAX_OUTPUTS }) : null} className="mt-1" />
          </div>
        </fieldset>

        <SwitchField label={t.services.form.noPlay} isSelected={form.noPlay} onChange={(noPlay) => patch({ noPlay })} />
        <SwitchField label={t.services.form.passthrough} help={t.services.form.passthroughHelp} isSelected={form.passthrough} onChange={(passthrough) => patch({ passthrough })} />
        {canDescramble || form.descramble ? (
          <SwitchField label={t.services.form.descramble} help={t.services.form.descrambleHelp} isSelected={form.descramble} onChange={(descramble) => patch({ descramble })} />
        ) : null}
        {canDescramble && form.descramble && (cams.length > 0 || form.cam) ? (
          <Select selectedKey={form.cam || "any"} onSelectionChange={(key) => patch({ cam: key === "any" ? "" : String(key) })} aria-label={t.services.form.cam}>
            <Label>{t.services.form.cam}</Label>
            <Select.Trigger>
              <Select.Value />
              <Select.Indicator />
            </Select.Trigger>
            <Select.Popover>
              <ListBox>
                <ListBox.Item id="any" textValue={t.services.form.camAny}>{t.services.form.camAny}</ListBox.Item>
                {[...cams.map((c) => ({ id: c.id, label: c.name || c.id })), ...(form.cam && !cams.some((c) => c.id === form.cam) ? [{ id: form.cam, label: form.cam }] : [])].map((c) => (
                  <ListBox.Item key={c.id} id={c.id} textValue={c.label}>{c.label}</ListBox.Item>
                ))}
              </ListBox>
            </Select.Popover>
          </Select>
        ) : null}

    </>) },
  ];

  return (
    <ResponsiveOverlay state={state} title={service ? t.services.form.editTitle : t.services.form.addTitle} footer={footer} size="xl">
      <Form id={FORM_ID} onSubmit={submit} className="flex flex-col gap-5" validationBehavior="aria">
        <div className="grid grid-cols-[1fr_8rem] gap-3">
          <TextField name="name" value={form.name} onChange={(name) => patch({ name })} isInvalid={!!visible.name} autoFocus>
            <Label>{t.services.form.name}</Label>
            <Input placeholder={t.services.form.namePlaceholder} />
            <FieldError>{message(visible.name)}</FieldError>
          </TextField>
          <TextField name="number" value={form.number} onChange={(number) => patch({ number })} isInvalid={!!visible.number}>
            <Label>{t.services.form.number}</Label>
            <Input inputMode="numeric" placeholder={t.services.form.numberPlaceholder} />
            <FieldError>{visible.number === "number-taken" ? fmt(t.services.errors["number-taken"], { name: takenNumbers?.[Number(form.number.trim())] ?? "" }) : message(visible.number)}</FieldError>
          </TextField>
        </div>
        <p className="-mt-3 text-xs text-[var(--muted)]">{t.services.form.numberHelp}</p>

        <FormTabs tabs={tabs} selected={tab} onSelect={setTab} label={t.services.title} />

        {serverError ? <p role="alert" className="text-sm text-[var(--danger)]">{serverError}</p> : null}
      </Form>
    </ResponsiveOverlay>
  );
}
