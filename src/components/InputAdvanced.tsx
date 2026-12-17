import { useEffect, useState } from "react";
import { Button, FieldError, Input, Label, TextField } from "@heroui/react";
import { Plus, Trash2 } from "lucide-react";
import type { InputRow, MapRow, ServiceForm, ServiceFormErrorCode } from "../core/agent/form";
import { languageLabel, LANG_NONE } from "../core/agent/languages";
import { fmt, t } from "../i18n/es";
import { LanguageSelect } from "./LanguageSelect";
import { SwitchField } from "./SwitchField";

interface Props {
  input: InputRow;
  index: number;
  /** Output PIDs of the form's structure, to suggest in the rules. */
  outPids: string[];
  /** Streams of the structure that carry a language (audio, subtitles). */
  langStreams: ServiceForm["streams"];
  /** What this input brings for each output PID: a code, null for none, absent when unknown. */
  sources: Record<string, string | null>;
  /** A passthrough service does not rebuild its PMT: the language cannot be chosen. */
  passthrough: boolean;
  mapError?: ServiceFormErrorCode;
  liveError?: ServiceFormErrorCode;
  message: (code: ServiceFormErrorCode | undefined) => string | undefined;
  onChange: (changes: Partial<InputRow>) => void;
}

/** Collapsed by default: the PID map and the event window of one input. Nothing here is needed for an ordinary input. */
export function InputAdvanced({ input, index, outPids, langStreams, sources, passthrough, mapError, liveError, message, onChange }: Props) {
  const langs = input.langs ?? {};
  const chosen = langStreams.filter((st) => (langs[st.pid.trim()] ?? "") !== "").length;
  const setLang = (pid: string, value: string) => onChange({ langs: { ...langs, [pid]: value } });
  const rows = input.map ?? [];
  const setRow = (i: number, changes: Partial<MapRow>) => onChange({ map: rows.map((r, k) => (k === i ? { ...r, ...changes } : r)) });
  // Closed until someone opens it; it opens by itself when it holds a problem, and stays open while it is fixed.
  const [open, setOpen] = useState(false);
  const problem = Boolean(mapError || liveError);
  useEffect(() => {
    if (problem) setOpen(true);
  }, [problem]);
  return (
    <details className="rounded-lg border border-[var(--border)] bg-[var(--surface)] px-2.5 py-1.5 text-sm" open={open} onToggle={(e) => setOpen(e.currentTarget.open)} data-testid={`input-advanced-${index}`}>
      <summary className="cursor-pointer text-xs font-medium text-[var(--muted)]">
        {t.services.form.advanced}
        {chosen && !passthrough ? ` · ${fmt(t.services.form.inputLangSummary, { n: chosen })}` : ""}
        {rows.length ? ` · ${fmt(t.services.form.mapSummary, { n: rows.length })}` : ""}
        {input.liveEnabled ? ` · ${t.services.live.open}` : ""}
      </summary>
      <div className="mt-2 flex flex-col gap-3">
        <p className="text-xs text-[var(--muted)]">{t.services.form.advancedHelp}</p>

        {langStreams.length ? (
          <fieldset className="flex flex-col gap-2" data-testid={`input-langs-${index}`}>
            <legend className="text-xs font-semibold">{t.services.form.inputLangTitle}</legend>
            <p className="text-xs text-[var(--muted)]">{t.services.form.inputLangHelp}</p>
            {passthrough ? <p role="note" className="text-xs text-[var(--warning)]">{t.services.form.langPassthrough}</p> : null}
            {langStreams.map((st) => {
              const pid = st.pid.trim();
              const here = sources[pid];
              const structure = st.outLang.trim().toLowerCase();
              const follow = structure
                ? fmt(t.services.form.inputLangFollowIs, { lang: structure === LANG_NONE ? t.services.form.langNone : languageLabel(structure) })
                : t.services.form.inputLangFollow;
              return (
                <div key={pid} className="flex flex-col gap-1">
                  <LanguageSelect
                    mode="output" value={langs[pid] ?? ""} onChange={(v) => setLang(pid, v)} followLabel={follow}
                    label={fmt(t.services.form.inputLangPid, { pid, kind: st.kind === "audio" ? t.services.audio : t.services.subtitles })}
                    ariaLabel={fmt(t.services.form.inputLangAria, { pid, n: index + 1 })}
                    isDisabled={passthrough} testId={`input-lang-${index}-${pid}`}
                  />
                  {here === null ? (
                    <p className="text-xs text-[var(--muted)]">{t.services.form.inputLangHereNone}</p>
                  ) : here ? (
                    <p className="text-xs text-[var(--muted)]">{fmt(t.services.form.inputLangHere, { lang: languageLabel(here) })}</p>
                  ) : null}
                </div>
              );
            })}
          </fieldset>
        ) : null}

        <fieldset className="flex flex-col gap-2">
          <legend className="text-xs font-semibold">{t.services.form.mapTitle}</legend>
          <p className="text-xs text-[var(--muted)]">{t.services.form.mapHelp}</p>
          {rows.map((row, i) => (
            <div key={i} className="flex flex-wrap items-start gap-2">
              <TextField className="w-24" value={row.outPid} onChange={(outPid) => setRow(i, { outPid })} isInvalid={!!mapError} aria-label={`${t.services.form.mapOut} ${i + 1}`}>
                <Input inputMode="numeric" placeholder={outPids[0] ?? t.services.form.mapOut} list={`out-pids-${index}`} />
              </TextField>
              <TextField className="w-24" value={row.inPid} onChange={(inPid) => setRow(i, { inPid })} isInvalid={!!mapError} aria-label={`${t.services.form.mapIn} ${i + 1}`}>
                <Input inputMode="numeric" placeholder={t.services.form.mapIn} />
              </TextField>
              <TextField className="w-20" value={row.lang} onChange={(lang) => setRow(i, { lang })} isDisabled={row.inPid.trim() !== ""} isInvalid={!!mapError} aria-label={`${t.services.form.mapLang} ${i + 1}`}>
                <Input autoCapitalize="none" spellCheck={false} maxLength={3} placeholder={t.services.form.mapLang} />
              </TextField>
              <TextField className="w-20" value={row.index} onChange={(idx) => setRow(i, { index: idx })} isDisabled={row.inPid.trim() !== ""} isInvalid={!!mapError} aria-label={`${t.services.form.mapIndex} ${i + 1}`}>
                <Input inputMode="numeric" placeholder={t.services.form.mapIndex} />
              </TextField>
              <Button isIconOnly size="sm" variant="ghost" aria-label={t.services.form.mapRemove} onPress={() => onChange({ map: rows.filter((_, k) => k !== i) })}>
                <Trash2 size={14} aria-hidden />
              </Button>
            </div>
          ))}
          <datalist id={`out-pids-${index}`}>{outPids.map((p) => <option key={p} value={p} />)}</datalist>
          {mapError ? <p role="alert" className="text-xs text-[var(--danger)]">{message(mapError)}</p> : null}
          <div>
            <Button size="sm" variant="tertiary" onPress={() => onChange({ map: [...rows, { outPid: outPids[rows.length] ?? "", inPid: "", lang: "", index: "" }] })}>
              <Plus size={14} aria-hidden />
              {t.services.form.mapAdd}
            </Button>
          </div>
        </fieldset>

        <fieldset className="flex flex-col gap-2">
          <SwitchField label={t.services.form.liveEnable} help={t.services.form.liveHelp} isSelected={input.liveEnabled === true} onChange={(liveEnabled) => onChange({ liveEnabled })} />
          {input.liveEnabled ? (
            <div className="flex flex-wrap items-start gap-2">
              <TextField className="w-52" value={input.liveFrom ?? ""} onChange={(liveFrom) => onChange({ liveFrom })} isInvalid={!!liveError} aria-label={t.services.form.liveFrom}>
                <Label className="text-xs text-[var(--muted)]">{t.services.form.liveFrom}</Label>
                <Input type="datetime-local" />
              </TextField>
              <TextField className="w-52" value={input.liveTo ?? ""} onChange={(liveTo) => onChange({ liveTo })} isInvalid={!!liveError} aria-label={t.services.form.liveTo}>
                <Label className="text-xs text-[var(--muted)]">{t.services.form.liveTo}</Label>
                <Input type="datetime-local" />
              </TextField>
              <TextField className="w-44" value={input.liveTakeAfterSec ?? ""} onChange={(liveTakeAfterSec) => onChange({ liveTakeAfterSec })} isInvalid={!!liveError} aria-label={t.services.form.liveTake}>
                <Label className="text-xs text-[var(--muted)]">{t.services.form.liveTake}</Label>
                <Input inputMode="numeric" placeholder="2" />
              </TextField>
              <TextField className="w-44" value={input.liveHoldSec ?? ""} onChange={(liveHoldSec) => onChange({ liveHoldSec })} isInvalid={!!liveError} aria-label={t.services.form.liveHold}>
                <Label className="text-xs text-[var(--muted)]">{t.services.form.liveHold}</Label>
                <Input inputMode="numeric" placeholder="5" />
                <FieldError>{message(liveError)}</FieldError>
              </TextField>
            </div>
          ) : null}
        </fieldset>
      </div>
    </details>
  );
}
