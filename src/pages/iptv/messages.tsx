import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { Button, Card, Chip, Form, Label, TextArea, TextField, ToggleButton, toast, useOverlayState } from "@heroui/react";
import { Repeat, Bell, Tv, Users, Clock, Radio, Megaphone, Pause, Pencil, Play, Plus, Trash2, Upload } from "lucide-react";
import { type IptvApi, messageLive, type IptvMessage, type MessageKind, type MessageTarget, type MessagePosition, MESSAGE_POSITIONS } from "../../core/agent/iptv";
import { Choice } from "../../components/Choice";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { SwitchField } from "../../components/SwitchField";
import { fmt } from "../../i18n/es";
import { Confirm, Danger, Field, FormGroup, FormSteps, Pick, T, day, errorText, type Catalog, when } from "./shared";

/** A unix time as the value of a datetime-local input, and back (0 when empty). */
export const toLocalInput = (unix?: number) => {
  if (!unix) return "";
  const d = new Date(unix * 1000);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
};

export const fromLocalInput = (v: string) => (v ? Math.floor(new Date(v).getTime() / 1000) || 0 : 0);

export function messageState(m: IptvMessage, now = new Date()): "on" | "scheduled" | "paused" | "ended" {
  const u = now.getTime() / 1000;
  if (!m.active) return "paused";
  if ((m.ends && u >= m.ends) || (m.kind === "evento" && u > (m.eventAt ?? 0) + 3600)) return "ended";
  return messageLive(m, now) ? "on" : "scheduled";
}

export const MESSAGE_COLOR = { on: "success", scheduled: "accent", paused: "default", ended: "default" } as const;

/** The TV screen in small: nine places to pick (the sides, the corners, the middle), the one picked lit as the TV
 * will show it. Arrow keys move between them in two dimensions and pick as they go, as in a radio group. */
export function PlacePicker({ value, onChange }: { value: MessagePosition; onChange: (v: MessagePosition) => void }) {
  const M = T.msg;
  const cells = useRef<Array<HTMLButtonElement | null>>([]);
  // Runs in the capture phase, before the toggle group's own (one-dimensional) arrow keys.
  const move = (event: React.KeyboardEvent) => {
    const step = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -3, ArrowDown: 3 }[event.key];
    const i = cells.current.findIndex((c) => c === event.target);
    if (step === undefined || i < 0) return;
    event.stopPropagation();
    const next = i + step;
    if (next < 0 || next > 8 || (Math.abs(step) === 1 && Math.floor(next / 3) !== Math.floor(i / 3))) return;
    const p = MESSAGE_POSITIONS[next];
    if (!p) return;
    event.preventDefault();
    onChange(p);
    cells.current[next]?.focus();
  };
  return (
    <div className="flex flex-col gap-2" onKeyDownCapture={move}>
      <Label id="iptv-msg-place-label">{M.position}</Label>
      <Choice<MessagePosition> aria-labelledby="iptv-msg-place-label" value={value} onChange={onChange} isDetached data-testid="iptv-msg-place"
        className="grid aspect-video w-full max-w-[15rem] grid-cols-3 grid-rows-3 gap-1.5 rounded-xl border-[6px] border-[var(--foreground)] bg-[var(--surface-secondary)] p-1.5">
        {MESSAGE_POSITIONS.map((p, i) => {
          const on = value === p;
          return (
            <ToggleButton key={p} id={p} ref={(el: HTMLButtonElement | null) => { cells.current[i] = el; }} aria-label={M.positions[p]} excludeFromTabOrder={!on}
              className={`plain size-full rounded-md transition-colors ${on ? "bg-[var(--accent)]" : "bg-[var(--surface)] hover:bg-[color-mix(in_oklab,var(--accent)_25%,var(--surface))]"}`}>
              <span aria-hidden title={M.positions[p]} className="block size-full" />
            </ToggleButton>
          );
        })}
      </Choice>
      <p className="text-xs text-[var(--muted)]"><span className="font-medium text-[var(--foreground)]">{M.positions[value]}</span> · {M.positionHelp}</p>
    </div>
  );
}

export function MessageForm({ state, api, catalog, editing, onDone }: {
  state: ReturnType<typeof useOverlayState>; api: IptvApi; catalog: Catalog; editing: IptvMessage | null; onDone: () => void;
}) {
  const M = T.msg;
  const [kind, setKind] = useState<MessageKind>(editing?.kind ?? "recordatorio");
  const [title, setTitle] = useState(editing?.title ?? "");
  const [text, setText] = useState(editing?.text ?? "");
  const [channel, setChannel] = useState(editing?.channel ?? "");
  const [eventAt, setEventAt] = useState(toLocalInput(editing?.eventAt));
  const [target, setTarget] = useState<MessageTarget>(editing?.target ?? "todos");
  const [value, setValue] = useState(editing?.targetValue ?? "");
  const [startAt, setStartAt] = useState(Boolean(editing?.starts)); // false: it begins as soon as it is saved
  const [starts, setStarts] = useState(toLocalInput(editing?.starts));
  const [seconds, setSeconds] = useState(editing?.seconds ? String(editing.seconds) : "");
  const [place, setPlace] = useState<MessagePosition | "">(editing?.position ?? "");
  const [ends, setEnds] = useState(toLocalInput(editing?.ends));
  const [from, setFrom] = useState(editing?.from ?? "");
  const [to, setTo] = useState(editing?.to ?? "");
  const [perDay, setPerDay] = useState(String(editing?.maxPerDay || 1));
  const [once, setOnce] = useState(Boolean(editing?.once));
  const [kids, setKids] = useState(Boolean(editing?.kids));
  const [active, setActive] = useState(editing?.active ?? true);
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  // The picture: what is shown (the saved one, or the one just picked) and whether it changed.
  const [image, setImage] = useState("");
  const [imageChanged, setImageChanged] = useState(false);
  const imageInput = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (editing?.image) api.messageImage(editing.id).then(setImage, () => undefined);
  }, [api, editing]);
  const pickImage = (f?: File) => {
    if (!f) return;
    if (f.size > 8 << 20) {
      setError(M.imageTooBig);
      return;
    }
    const reader = new FileReader();
    reader.onload = () => { setImage(String(reader.result)); setImageChanged(true); setError(""); };
    reader.readAsDataURL(f);
  };

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (kind === "evento" && (!channel || !eventAt)) {
      setError(M.needEvent);
      return;
    }
    if (startAt && !starts) {
      setError(M.needStart);
      return;
    }
    const secs = seconds.trim() ? Number.parseInt(seconds, 10) : 0;
    if (kind === "banner" && seconds.trim() && !(secs >= 3 && secs <= 600)) {
      setError(M.secondsBad);
      return;
    }
    setPending(true);
    try {
      const saved = await api.saveMessage({
        ...(editing ? { id: editing.id } : {}), kind, title: title.trim(), text: text.trim(), target, targetValue: target === "todos" ? "" : value.trim(),
        channel: kind === "evento" ? channel : "", eventAt: kind === "evento" ? fromLocalInput(eventAt) : 0,
        starts: startAt ? fromLocalInput(starts) : 0, ends: fromLocalInput(ends), from, to,
        seconds: kind === "banner" ? secs : 0, position: kind === "banner" || kind === "recordatorio" ? place || undefined : undefined, maxPerDay: once ? 1 : Number.parseInt(perDay, 10) || 1, once, kids, active,
      });
      if (imageChanged) {
        try {
          if (image) await api.saveMessageImage(saved.id, image);
          else if (editing?.image) await api.deleteMessageImage(saved.id);
        } catch (e) {
          toast.danger(fmt(M.imageSaveFailed, { error: errorText(e) }));
        }
      }
      toast.success(T.saved);
      onDone();
      state.close();
    } catch (e) {
      setError(errorText(e));
      setPending(false);
    }
  };

  return (
    <ResponsiveOverlay state={state} title={editing ? `${T.edit}: ${editing.title}` : M.add} size="xl"
      footer={<Button variant="primary" type="submit" form="iptv-msg" isPending={pending} isDisabled={!title.trim() || (target !== "todos" && !value.trim())}>{T.save}</Button>}>
      <Form id="iptv-msg" onSubmit={submit} className="flex flex-col gap-4" validationBehavior="aria">
        {error ? <Danger>{error}</Danger> : null}
        <FormSteps label={T.form.parts} steps={[
          { id: "content", title: M.partContent, icon: Megaphone, invalid: kind === "evento" && (!channel || !eventAt), content: (<>
            <FormGroup title={M.partContent} help={M.kindHelp[kind]} icon={Megaphone} cols={1}>
              <Pick label={M.kind} value={kind} onChange={(v) => setKind(v as MessageKind)} options={(Object.keys(M.kinds) as MessageKind[]).map((k) => [k, M.kinds[k]])} />
              <Field label={M.title} value={title} onChange={setTitle} testId="iptv-msg-title" />
              <TextField value={text} onChange={setText}>
                <Label>{M.text}</Label>
                <TextArea rows={2} data-testid="iptv-msg-text" />
                <p className="text-xs text-[var(--muted)]">{M.textHelp}</p>
              </TextField>
            </FormGroup>
            {kind === "evento" ? (
              <FormGroup title={M.partEvent} help={M.partEventHelp} icon={Radio}>
                <Pick label={M.channel} value={channel} onChange={setChannel} options={[["", T.none], ...catalog.channels.filter((c) => !c.hidden).map((c): [string, string] => [c.serviceId, c.name])]} />
                <Field label={M.eventAt} type="datetime-local" value={eventAt} onChange={setEventAt} testId="iptv-msg-event" />
              </FormGroup>
            ) : null}
            {kind !== "banner" ? (
              <FormGroup title={M.image} help={M.imageHelp} icon={Upload} cols={1} testId="iptv-msg-image">
                <div className="flex flex-wrap items-center gap-3">
                  {image ? <img src={image} alt={M.image} className="h-24 max-w-[12rem] rounded-lg object-cover" /> : null}
                  {/* native: hidden file picker opened from a HeroUI Button; HeroUI has no file trigger */}
                  <input ref={imageInput} type="file" accept="image/png,image/jpeg,image/webp" className="hidden" onChange={(e) => { pickImage(e.target.files?.[0]); e.target.value = ""; }} />
                  <Button size="sm" variant="secondary" onPress={() => imageInput.current?.click()}><Upload size={14} aria-hidden /> {M.imagePick}</Button>
                  {image ? <Button size="sm" variant="ghost" onPress={() => { setImage(""); setImageChanged(true); }}><Trash2 size={14} aria-hidden /> {M.imageRemove}</Button> : null}
                </div>
              </FormGroup>
            ) : null}
          </>) },
          (kind === "banner" || kind === "recordatorio") && { id: "screen", title: M.partScreen, icon: Tv, content: (
            <FormGroup title={M.partScreen} help={kind === "banner" ? M.partScreenHelpBanner : M.partScreenHelpReminder} icon={Tv}>
              <PlacePicker value={place || (kind === "banner" ? "abajo" : "centro")} onChange={setPlace} />
              {kind === "banner" ? (
                <div className="flex flex-col gap-1">
                  <Field label={M.seconds} mode="numeric" value={seconds} onChange={setSeconds} testId="iptv-msg-seconds" />
                  <p className="text-xs text-[var(--muted)]">{M.secondsHelp}</p>
                </div>
              ) : null}
            </FormGroup>
          ) },
          { id: "target", title: M.target, icon: Users, invalid: target !== "todos" && !value.trim(), content: (
            <FormGroup title={M.target} help={M.partTargetHelp} icon={Users}>
              <Pick label={M.targetPick} value={target} onChange={(v) => { setTarget(v as MessageTarget); setValue(""); }} options={(Object.keys(M.targets) as MessageTarget[]).map((k) => [k, M.targets[k]])} />
              {target === "paquete" ? <Pick label={M.targets.paquete} value={value} onChange={setValue} options={[["", T.none], ...catalog.packages.map((p): [string, string] => [String(p.id), p.name])]} /> : null}
              {target === "estado" ? <Pick label={M.targets.estado} value={value} onChange={setValue} options={[["", T.none], ...(Object.keys(M.states) as Array<keyof typeof M.states>).map((k): [string, string] => [k, M.states[k]])]} /> : null}
              {target === "zona" ? <Field label={M.zone} value={value} onChange={setValue} /> : null}
              {target === "abonado" ? <Field label={M.subscriber} value={value} onChange={setValue} testId="iptv-msg-sub" /> : null}
              <div className="sm:col-span-2"><SwitchField label={M.kids} help={M.kidsHelp} isSelected={kids} onChange={setKids} /></div>
            </FormGroup>
          ) },
          { id: "when", title: M.when, icon: Clock, invalid: startAt && !starts, content: (<>
            <FormGroup title={M.repeat} help={once ? M.onceHelp : M.repeatHelp} icon={Repeat} cols={1}>
              <Pick label={M.repeat} value={once ? "once" : "daily"} onChange={(v) => setOnce(v === "once")} options={[["once", M.repeatOnce], ["daily", M.repeatDaily]]} />
            </FormGroup>
            <FormGroup title={M.partDates} help={once ? M.datesHelpOnce : M.datesHelp} icon={Clock}>
              <Pick label={M.startMode} value={startAt ? "at" : "now"} onChange={(v) => setStartAt(v === "at")} options={[["now", M.startNow], ["at", M.startAt]]} />
              {startAt ? <Field label={M.starts} type="datetime-local" value={starts} onChange={setStarts} testId="iptv-msg-starts" /> : <span className="hidden sm:block" />}
              <Field label={M.ends} type="datetime-local" value={ends} onChange={setEnds} />
            </FormGroup>
            <FormGroup title={once ? M.partOnce : M.partHours} help={M.hoursHelp} icon={Bell} cols={once ? 2 : 3}>
              <Field label={M.from} type="time" value={from} onChange={setFrom} />
              <Field label={M.to} type="time" value={to} onChange={setTo} />
              {once ? null : <Field label={M.perDay} mode="numeric" value={perDay} onChange={setPerDay} />}
            </FormGroup>
            <SwitchField label={M.active} isSelected={active} onChange={setActive} />
          </>) },
        ]} />
      </Form>
    </ResponsiveOverlay>
  );
}

export function MessagesSection({ api, catalog }: { api: IptvApi; catalog: Catalog }) {
  const M = T.msg;
  const [list, setList] = useState<IptvMessage[] | null>(null);
  const [failed, setFailed] = useState<ReturnType<typeof problemOf> | null>(null);
  const [editing, setEditing] = useState<IptvMessage | null>(null);
  const [target, setTarget] = useState<IptvMessage | null>(null);
  const formState = useOverlayState();
  const removeState = useOverlayState();
  const load = useCallback(async () => {
    try {
      setList(await api.messages());
      setFailed(null);
    } catch (e) {
      setFailed(problemOf(e));
    }
  }, [api]);
  useEffect(() => { void load(); }, [load]);

  const whom = (m: IptvMessage) => {
    const v = m.targetValue ?? "";
    switch (m.target) {
      case "todos": return M.everybody;
      case "paquete": return `${M.targets.paquete}: ${catalog.packages.find((p) => String(p.id) === v)?.name ?? v}`;
      case "estado": return M.states[v as keyof typeof M.states] ?? v;
      case "zona": return `${M.zone}: ${v}`;
      case "abonado": return `${M.subscriber}: ${v}`;
    }
  };
  const toggle = async (m: IptvMessage) => {
    try {
      await api.saveMessage({ ...m, active: !m.active });
      void load();
    } catch (e) {
      toast.danger(errorText(e));
    }
  };

  if (list === null) return failed ? <ErrorView title={T.loadFailed} problem={failed} onRetry={load} /> : <LoadingView rows={3} />;
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-start gap-3">
        <p className="max-w-2xl flex-1 text-sm text-[var(--muted)]">{M.intro}</p>
        <Button variant="primary" onPress={() => { setEditing(null); formState.open(); }}><Plus size={16} aria-hidden /> {M.add}</Button>
      </div>
      {list.length === 0 ? <EmptyView icon={Megaphone} title={T.tabs.messages} text={M.empty} /> : null}
      <ul className="grid gap-2 sm:grid-cols-2" data-testid="iptv-messages">
        {list.map((m) => {
          const st = messageState(m);
          return (
            <li key={m.id}>
              <Card>
                <Card.Content className="flex flex-col gap-1 text-left">
                  <div className="flex items-center gap-2">
                    <Chip size="sm" variant="soft" color={MESSAGE_COLOR[st]}>{M[st]}</Chip>
                    <span className="min-w-0 flex-1 truncate text-xs text-[var(--muted)]">{M.kinds[m.kind]}{m.once ? ` · ${M.onceTag}` : ""}{m.image ? ` · ${M.image.toLowerCase()}` : ""}</span>
                    <Button isIconOnly size="sm" variant="ghost" aria-label={`${m.active ? M.pause : M.resume}: ${m.title}`} onPress={() => void toggle(m)}>{m.active ? <Pause size={14} /> : <Play size={14} />}</Button>
                    <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.edit}: ${m.title}`} onPress={() => { setEditing(m); formState.open(); }}><Pencil size={14} /></Button>
                    <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.remove}: ${m.title}`} onPress={() => { setTarget(m); removeState.open(); }}><Trash2 size={14} /></Button>
                  </div>
                  <div className="min-w-0">
                    <p className="font-semibold">{m.title}</p>
                    {m.text ? <p className="line-clamp-2 text-sm text-[var(--muted)]">{m.text}</p> : null}
                    <p className="mt-1 text-xs text-[var(--muted)]">
                      {whom(m)}
                      {m.kind === "evento" && m.eventAt ? ` · ${catalog.channels.find((c) => c.serviceId === m.channel)?.name ?? m.channel} · ${when(m.eventAt)}` : ""}
                      {m.from ? ` · ${m.from}–${m.to}` : ""}
                      {m.ends ? ` · ${M.ends.toLowerCase()} ${day(m.ends)}` : ""}
                      {m.position ? ` · ${M.positions[m.position]}` : ""}
                      {m.seconds ? ` · ${fmt(M.secondsShort, { n: m.seconds })}` : ""}
                    </p>
                    <p className="text-xs text-[var(--muted)]">{m.once ? fmt(m.reach === 1 ? M.statsOnceOne : M.statsOnce, { n: m.reach ?? 0, closed: m.closed }) : fmt(m.kind === "evento" ? M.stats : M.statsPlain, { shown: m.shown, closed: m.closed, watched: m.watched })}</p>
                  </div>
                </Card.Content>
              </Card>
            </li>
          );
        })}
      </ul>
      {formState.isOpen ? <MessageForm key={editing?.id ?? "new"} state={formState} api={api} catalog={catalog} editing={editing} onDone={() => void load()} /> : null}
      <Confirm state={removeState} title={M.removeTitle} body={target?.title ?? ""} action={T.remove} onConfirm={async () => {
        if (!target) return;
        await api.deleteMessage(target.id);
        toast.success(T.removed);
        void load();
      }} />
    </div>
  );
}

// ---------------------------------------------------------------------------------------------------------------
// Channels and categories
