import { useEffect, useState, type FormEvent } from "react";
import { Alert, Button, Form, Input, Label, TextArea, TextField, toast, useOverlayState } from "@heroui/react";
import { Tv, Users, Copy, KeyRound, Network } from "lucide-react";
import { USERNAME_RE, fromDateInput, generatePassword, suggestUsername, validPassword, type IptvApi, type IptvAccess, type IptvState, type IptvSubscriber } from "../../core/agent/iptv";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { SwitchField } from "../../components/SwitchField";
import { fmt } from "../../i18n/es";
import { Checks, Danger, Field, FormGroup, FormSteps, Pick, T, blankSub, copy, errorText, subForm, type Catalog, type SubForm } from "./shared";

export function SubscriberForm({ state, api, catalog, editing, taken, onDone }: {
  state: ReturnType<typeof useOverlayState>; api: IptvApi; catalog: Catalog; editing: IptvSubscriber | null; taken: (u: string) => boolean;
  onDone: (created?: { username: string; password: string }) => void;
}) {
  const isNew = !editing;
  const linked = Boolean(editing?.argosServiceId);
  const [f, setF] = useState<SubForm>(() => (editing ? subForm(editing) : blankSub(catalog.packages)));
  const [touchedUser, setTouchedUser] = useState(false);
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const set = <K extends keyof SubForm>(k: K) => (v: SubForm[K]) => setF((p) => ({ ...p, [k]: v }));

  const userOk = !isNew || USERNAME_RE.test(f.username);
  const passOk = !isNew || validPassword(f.password);
  const packages: Array<[string, string]> = [["0", T.none], ...catalog.packages.filter((p) => !p.argosPlanId || String(p.id) === f.packageId).map((p): [string, string] => [String(p.id), `${p.name} · ${p.screens} ${T.sub.screens.toLowerCase()}`])];

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setPending(true);
    setError("");
    const body = {
      name: f.name.trim(), contact: f.contact.trim(), zone: f.zone.trim(), note: f.note.trim(), kind: f.kind,
      packageId: Number(f.packageId) || 0, bouquets: f.bouquets, screens: Number.parseInt(f.screens, 10) || 0,
      expiresAt: fromDateInput(f.expires), state: f.state, overdue: f.overdue, access: f.access,
      deviceDefaults: { mode: (f.devMode || undefined) as "stb" | "app" | undefined, delivery: f.devDelivery || undefined, fallback: (f.devDelivery && f.devFallback) || undefined },
    };
    try {
      if (editing) {
        await api.updateSubscriber({ ...editing, ...body });
        toast.success(T.saved);
        onDone();
      } else {
        await api.createSubscriber({ ...body, username: f.username.trim().toLowerCase(), password: f.password });
        toast.success(T.sub.created);
        onDone({ username: f.username.trim().toLowerCase(), password: f.password });
      }
      state.close();
    } catch (e) {
      setError(errorText(e));
      setPending(false);
    }
  };

  return (
    <ResponsiveOverlay
      state={state}
      title={isNew ? T.sub.add : `${T.edit}: ${editing?.username}`}
      size="xl"
      footer={<Button variant="primary" type="submit" form="iptv-sub" isPending={pending} isDisabled={!userOk || !passOk}>{T.save}</Button>}
    >
      <Form id="iptv-sub" onSubmit={submit} className="flex flex-col gap-4" validationBehavior="aria">
        {error ? <Danger>{error}</Danger> : null}
        {linked ? <Alert status="accent"><Alert.Indicator /><Alert.Content><Alert.Description>{T.argosOwned}</Alert.Description></Alert.Content></Alert> : null}
        <FormSteps label={T.form.parts} steps={[
          { id: "who", title: T.form.subWho, icon: Users, content: (<>
        <FormGroup title={T.form.subWho} help={T.form.subWhoHelp} icon={Users}>
          <Field label={T.sub.name} value={f.name} disabled={linked} testId="iptv-sub-name" onChange={(v) => {
            setF((p) => ({ ...p, name: v, ...(isNew && !touchedUser ? { username: v.trim() ? suggestUsername(v, taken) : "" } : {}) }));
          }} />
          <Field label={T.sub.contact} value={f.contact} onChange={set("contact")} disabled={linked} />
          <Field label={T.sub.zone} value={f.zone} onChange={set("zone")} disabled={linked} />
          <Pick label={T.sub.kind} value={f.kind} onChange={(v) => set("kind")(v as "hogar" | "sitio")} disabled={linked}
            options={[["hogar", T.sub.kindHome], ["sitio", T.sub.kindSite]]} />
        </FormGroup>
        <TextField value={f.note} onChange={set("note")}>
          <Label>{T.sub.note}</Label>
          <TextArea rows={2} />
        </TextField>
          </>) },
          isNew && { id: "access", title: T.form.subAccess, icon: KeyRound, invalid: (f.username !== "" && !userOk) || !passOk, content: (
          <FormGroup title={T.form.subAccess} help={T.form.subAccessHelp} icon={KeyRound}>
              <TextField value={f.username} onChange={(v) => { setTouchedUser(true); set("username")(v.toLowerCase()); }} isInvalid={f.username !== "" && !userOk}>
                <Label>{T.sub.username}</Label>
                <Input fullWidth autoCapitalize="none" autoCorrect="off" spellCheck={false} data-testid="iptv-sub-user" />
                <p className="text-xs text-[var(--muted)]">{T.sub.usernameHelp}</p>
              </TextField>
              <TextField value={f.password} onChange={set("password")} isInvalid={!passOk} className="min-w-0">
                <Label>{T.sub.password}</Label>
                <div className="flex min-w-0 gap-2">
                  <Input fullWidth autoCapitalize="none" autoCorrect="off" spellCheck={false} className="min-w-0 font-mono" data-testid="iptv-sub-pass" />
                  <Button variant="secondary" className="shrink-0" onPress={() => set("password")(generatePassword())}>{T.sub.generate}</Button>
                </div>
                <p className="text-xs text-[var(--muted)]">{T.sub.passwordHelp}</p>
              </TextField>
          </FormGroup>
          ) },
          { id: "service", title: T.form.subService, icon: Tv, content: (
        <FormGroup title={T.form.subService} help={T.form.subServiceHelp} icon={Tv}>
          <Pick label={T.sub.package} value={f.packageId} onChange={set("packageId")} options={packages} disabled={linked} />
          <Pick label={T.sub.state} value={f.state} onChange={(v) => set("state")(v as IptvState)} disabled={linked}
            options={(["activo", "pendiente", "corte", "baja"] as const).map((s): [string, string] => [s, T.state[s]])} />
          <Field label={T.sub.screens} help={T.sub.screensHelp} value={f.screens} onChange={set("screens")} mode="numeric" disabled={linked} />
          <Field label={T.sub.expires} help={T.sub.expiresHelp} value={f.expires} onChange={set("expires")} type="date" disabled={linked} />
          {!linked ? <div className="sm:col-span-2"><SwitchField label={T.sub.overdue} isSelected={f.overdue} onChange={set("overdue")} /></div> : null}
          {!linked ? (
            <div className="sm:col-span-2">
              <Checks label={T.sub.extraBouquets} items={catalog.bouquets.map((b) => ({ id: b.id, text: b.name, hint: fmt(T.pkg.channels, { n: b.channels.length }) }))}
                selected={f.bouquets} onChange={set("bouquets")} />
              <p className="mt-1 text-xs text-[var(--muted)]">{T.sub.extraHelp}</p>
            </div>
          ) : null}
        </FormGroup>
          ) },
          { id: "net", title: T.form.subNet, icon: Network, content: (
        <FormGroup title={T.form.subNet} help={T.sub.defaultsHelp} icon={Network} testId="iptv-sub-defaults">
          <div className="sm:col-span-2">
            <Pick label={T.sub.access} value={f.access} onChange={(v) => set("access")(v as IptvAccess)}
              options={[["", T.sub.accessAuto], ["fibra", T.sub.accessFiber], ["inalambrico", T.sub.accessWireless]]} />
            <p className="mt-1 text-xs text-[var(--muted)]">{T.sub.accessHelp}</p>
          </div>
            <Pick label={T.dev.mode} value={f.devMode} onChange={set("devMode")}
              options={[["", T.sub.defaultAuto], ["stb", T.dev.modes.stb], ["app", T.dev.modes.app]]} />
            <Pick label={T.dev.delivery} value={f.devDelivery} onChange={set("devDelivery")}
              options={[["", T.sub.defaultAuto], ...(["multicast", "http-ts", "hls"] as const).map((d): [string, string] => [d, T.dev.deliveries[d]])]} />
            <Pick label={T.dev.fallback} value={f.devFallback} onChange={set("devFallback")} disabled={!f.devDelivery}
              options={[["", T.sub.defaultAuto], ...(["multicast", "http-ts", "hls"] as const).filter((d) => d !== f.devDelivery).map((d): [string, string] => [d, T.dev.deliveries[d]])]} />
        </FormGroup>
          ) },
        ]} />
      </Form>
    </ResponsiveOverlay>
  );
}

// HandOverForm gives a line to a reseller or back to the operator. Full and paused resellers show but cannot be picked.
export function HandOverForm({ state, api, sub, onDone }: { state: ReturnType<typeof useOverlayState>; api: IptvApi; sub: IptvSubscriber; onDone: () => void }) {
  const [choices, setChoices] = useState<Awaited<ReturnType<IptvApi["resellerChoices"]>> | null>(null);
  const [owner, setOwner] = useState(sub.owner ?? "");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  useEffect(() => {
    api.resellerChoices().then(setChoices).catch((e) => setError(errorText(e)));
  }, [api]);
  const label = (r: NonNullable<typeof choices>[number]) => {
    const name = r.name ? `${r.name} (${r.username})` : r.username;
    if (r.disabled) return fmt(T.sub.handOverOff, { name });
    if (r.maxLines > 0 && r.lines >= r.maxLines && r.username !== sub.owner) return fmt(T.sub.handOverFull, { name, n: r.lines, max: r.maxLines });
    return name;
  };
  const blocked = (r: NonNullable<typeof choices>[number]) => r.username !== sub.owner && (r.disabled || (r.maxLines > 0 && r.lines >= r.maxLines));
  const picked = choices?.find((r) => r.username === owner);
  return (
    <ResponsiveOverlay state={state} title={fmt(T.sub.handOverTitle, { name: sub.username })}
      footer={<Button variant="primary" isPending={pending} isDisabled={owner === (sub.owner ?? "") || (picked ? blocked(picked) : false)} onPress={async () => {
        setPending(true);
        try {
          await api.handOver(sub.id, owner);
          toast.success(fmt(T.sub.handOverDone, { line: sub.username, who: owner || T.sub.handOverOperator }));
          onDone();
          state.close();
        } catch (e) {
          setError(errorText(e));
          setPending(false);
        }
      }}>{T.save}</Button>}>
      <div className="flex flex-col gap-3">
        <p className="text-sm text-[var(--muted)]">{T.sub.handOverHelp}</p>
        {error ? <Danger>{error}</Danger> : null}
        {choices && choices.length === 0 ? <p className="text-sm">{T.sub.handOverNone}</p> : null}
        <Pick label={T.sub.handOverWho} value={owner} onChange={setOwner} disabled={!choices}
          options={[["", T.sub.handOverOperator], ...(choices ?? []).map((r): [string, string] => [r.username, label(r)])]} />
      </div>
    </ResponsiveOverlay>
  );
}

export function PasswordForm({ state, api, sub, onDone }: { state: ReturnType<typeof useOverlayState>; api: IptvApi; sub: IptvSubscriber; onDone: (password: string) => void }) {
  const [password, setPassword] = useState(generatePassword());
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  return (
    <ResponsiveOverlay state={state} title={`${T.sub.changePassword}: ${sub.username}`}
      footer={<Button variant="primary" isPending={pending} isDisabled={!validPassword(password)} onPress={async () => {
        setPending(true);
        try {
          await api.setPassword(sub.id, password);
          toast.success(T.sub.passwordChanged);
          onDone(password);
          state.close();
        } catch (e) {
          setError(errorText(e));
          setPending(false);
        }
      }}>{T.save}</Button>}>
      <div className="flex flex-col gap-3">
        {error ? <Danger>{error}</Danger> : null}
        <div className="flex items-end gap-2">
          <TextField value={password} onChange={setPassword} isInvalid={!validPassword(password)} className="flex-1">
            <Label>{T.sub.password}</Label>
            <Input autoCapitalize="none" autoCorrect="off" spellCheck={false} className="font-mono" />
            <p className="text-xs text-[var(--muted)]">{T.sub.passwordHelp}</p>
          </TextField>
          <Button variant="secondary" className="mb-5" onPress={() => setPassword(generatePassword())}>{T.sub.generate}</Button>
        </div>
      </div>
    </ResponsiveOverlay>
  );
}

/** Ties a subscriber of Nodo to an Argos service; Argos answers with its data and owns it from then on. */
export function LinkForm({ state, api, sub, onDone }: { state: ReturnType<typeof useOverlayState>; api: IptvApi; sub: IptvSubscriber; onDone: () => void }) {
  const [service, setService] = useState("");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  return (
    <ResponsiveOverlay state={state} title={fmt(T.sub.linkTitle, { name: sub.name || sub.username })}
      footer={<Button variant="primary" isPending={pending} isDisabled={!service.trim()} onPress={async () => {
        setPending(true);
        try {
          const v = await api.linkSubscriber(sub.id, service.trim());
          toast.success(fmt(T.sub.linked, { service: v.argosServiceId ?? service.trim() }));
          onDone();
          state.close();
        } catch (e) {
          setError(errorText(e));
          setPending(false);
        }
      }}>{T.sub.linkAction}</Button>}>
      <div className="flex flex-col gap-3">
        <p className="text-sm text-[var(--muted)]">{T.sub.linkHelp}</p>
        {error ? <Danger>{error}</Danger> : null}
        <TextField value={service} onChange={setService} autoFocus>
          <Label>{T.sub.linkService}</Label>
          <Input autoCapitalize="none" autoCorrect="off" spellCheck={false} className="font-mono" />
          <p className="text-xs text-[var(--muted)]">{T.sub.linkServiceHelp}</p>
        </TextField>
      </div>
    </ResponsiveOverlay>
  );
}

export function AccessCard({ state, text }: { state: ReturnType<typeof useOverlayState>; text: string }) {
  return (
    <ResponsiveOverlay state={state} title={T.sub.shownOnce} footer={<Button variant="primary" onPress={() => void copy(text)}><Copy size={14} aria-hidden /> {T.sub.copyData}</Button>}>
      <div className="flex flex-col gap-2">
        <pre className="whitespace-pre-wrap break-all rounded bg-[var(--surface-secondary)] p-3 font-mono text-xs" data-testid="iptv-access">{text}</pre>
        <p className="text-xs text-[var(--muted)]">{T.sub.shownOnceHelp}</p>
      </div>
    </ResponsiveOverlay>
  );
}
