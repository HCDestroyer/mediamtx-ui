import { useCallback, useEffect, useState, type FormEvent } from "react";
import { Button, Card, Chip, Form, toast, useOverlayState } from "@heroui/react";
import { AudioLines, Baby, Eye, EyeOff, Pencil, Plus, RadioTower, Trash2, Users } from "lucide-react";
import { audioKind, type IptvApi, type IptvRadio, type RadioProbe } from "../../core/agent/iptv";
import { LogoPicker } from "../../components/LogoGallery";
import { EmptyView, ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { SwitchField } from "../../components/SwitchField";
import { fmt } from "../../i18n/es";
import { ChannelAvatar, Checks, Confirm, Danger, Field, FormGroup, FormSteps, T, errorText, type Catalog } from "./shared";

const validURL = (v: string) => /^https?:\/\/[^\s/@]+/i.test(v.trim());

/** What «Probar» found, in one line for the operator. */
export function probeText(p: RadioProbe): string {
  const R = T.radio;
  if (p.ok) {
    const kind = audioKind(p.format) || "audio";
    const parts = [fmt(R.probeOk, { kind, bitrate: p.bitrate ? ` ${p.bitrate} kbit/s` : "" }) + "."];
    if (p.name) parts.push(fmt(R.probeName, { name: p.name }));
    if (p.hls) parts.push(R.probeHls);
    if (p.titles) parts.push(R.probeTitles);
    return parts.join(" ");
  }
  return fmt(R.probeFail[p.code ?? "sin_respuesta"], { detail: p.detail ?? "" });
}

function RadioForm({ state, api, catalog, editing, next, onDone }: {
  state: ReturnType<typeof useOverlayState>; api: IptvApi; catalog: Catalog; editing: IptvRadio | null; next: number; onDone: () => void;
}) {
  const R = T.radio;
  const [name, setName] = useState(editing?.name ?? "");
  const [url, setUrl] = useState(editing?.url ?? "");
  const [logo, setLogo] = useState(editing?.logo ?? "");
  const [genre, setGenre] = useState(editing?.genre ?? "");
  const [packages, setPackages] = useState<number[]>(editing?.packages ?? []);
  // No package saved means every subscriber, also the ones with no package: that is said, not left to an empty list.
  const [everyone, setEveryone] = useState(!editing?.packages.length);
  const nobody = !everyone && packages.length === 0;
  const [kids, setKids] = useState(Boolean(editing?.kids));
  const [active, setActive] = useState(editing?.active ?? true);
  const [pos, setPos] = useState(String(editing?.pos ?? next));
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const badURL = url.trim() !== "" && !validURL(url);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (!validURL(url)) {
      setError(R.urlBad);
      return;
    }
    setPending(true);
    try {
      await api.saveRadio({ ...(editing ? { id: editing.id } : {}), name: name.trim(), url: url.trim(), logo, genre: genre.trim(), packages: everyone ? [] : packages, kids, active,
        pos: Math.max(0, Number.parseInt(pos, 10) || 0) });
      toast.success(T.saved);
      onDone();
      state.close();
    } catch (e) {
      setError(errorText(e));
      setPending(false);
    }
  };

  return (
    <ResponsiveOverlay state={state} title={editing ? `${T.edit}: ${editing.name}` : R.add} size="lg"
      footer={<Button variant="primary" type="submit" form="iptv-radio" isPending={pending} isDisabled={!name.trim() || !url.trim() || badURL || nobody}>{T.save}</Button>}>
      <Form id="iptv-radio" onSubmit={submit} className="flex flex-col gap-4" validationBehavior="aria">
        {error ? <Danger>{error}</Danger> : null}
        <FormSteps label={T.form.parts} steps={[
          { id: "data", title: R.partData, icon: RadioTower, invalid: !name.trim() || !url.trim() || badURL, content: (
            <FormGroup title={R.partData} help={R.partDataHelp} icon={RadioTower} cols={1}>
              <Field label={R.name} value={name} onChange={setName} testId="iptv-radio-name" />
              <Field label={R.url} value={url} onChange={setUrl} placeholder="http://radio.ejemplo:8000/live" help={badURL ? R.urlBad : R.urlHelp} testId="iptv-radio-url" />
              <Field label={R.genre} value={genre} onChange={setGenre} help={R.genreHelp} testId="iptv-radio-genre" />
              <LogoPicker api={api} name={name || R.name} value={logo} onChange={setLogo} />
            </FormGroup>
          ) },
          { id: "who", title: R.partWho, icon: Users, invalid: nobody, content: (
            <FormGroup title={R.partWho} help={R.partWhoHelp} icon={Users} cols={1}>
              <SwitchField label={R.everyone} help={R.everyoneHelp} isSelected={everyone} onChange={setEveryone} />
              {everyone ? null : (
                <>
                  <Checks label={R.packages} items={catalog.packages.map((p) => ({ id: p.id, text: p.name }))} selected={packages} onChange={setPackages} empty={T.pkg.empty} />
                  <p className={`text-xs ${nobody ? "text-[var(--danger)]" : "text-[var(--warning)]"}`} data-testid="iptv-radio-left-out">{nobody ? R.pickOne : R.leftOut}</p>
                </>
              )}
              <SwitchField label={R.kids} help={R.kidsHelp} isSelected={kids} onChange={setKids} />
              <SwitchField label={R.active} help={R.activeHelp} isSelected={active} onChange={setActive} />
              <Field label={R.pos} mode="numeric" value={pos} onChange={setPos} help={R.posHelp} testId="iptv-radio-pos" />
            </FormGroup>
          ) },
        ]} />
      </Form>
    </ResponsiveOverlay>
  );
}

/** Canales y paquetes → Radios: the stations of Nodo Play's Radio section. */
export function RadiosSection({ api, catalog }: { api: IptvApi; catalog: Catalog }) {
  const R = T.radio;
  const [list, setList] = useState<IptvRadio[] | null>(null);
  const [failed, setFailed] = useState<ReturnType<typeof problemOf> | null>(null);
  const [editing, setEditing] = useState<IptvRadio | null>(null);
  const [target, setTarget] = useState<IptvRadio | null>(null);
  const [probing, setProbing] = useState<number | null>(null);
  const [probes, setProbes] = useState<Record<number, RadioProbe>>({});
  const formState = useOverlayState();
  const removeState = useOverlayState();
  const load = useCallback(async () => {
    try {
      setList(await api.radios());
      setFailed(null);
    } catch (e) {
      setFailed(problemOf(e));
    }
  }, [api]);
  useEffect(() => { void load(); }, [load]);

  const toggle = async (r: IptvRadio) => {
    try {
      await api.saveRadio({ ...r, active: !r.active });
      void load();
    } catch (e) {
      toast.danger(errorText(e));
    }
  };
  const probe = async (r: IptvRadio) => {
    setProbing(r.id);
    try {
      const p = await api.probeRadio(r.id);
      setProbes((all) => ({ ...all, [r.id]: p }));
    } catch (e) {
      toast.danger(errorText(e));
    } finally {
      setProbing(null);
    }
  };
  const who = (r: IptvRadio) => (r.packages.length === 0 ? R.allPackages
    : r.packages.map((id) => catalog.packages.find((p) => p.id === id)?.name ?? `#${id}`).join(", "));

  if (list === null) return failed ? <ErrorView title={T.loadFailed} problem={failed} onRetry={load} /> : <LoadingView rows={3} />;
  const next = list.reduce((n, r) => Math.max(n, r.pos + 1), 1);
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-start gap-3">
        <p className="max-w-2xl flex-1 text-sm text-[var(--muted)]">{R.intro}</p>
        <Button variant="primary" onPress={() => { setEditing(null); formState.open(); }} data-testid="iptv-radio-add"><Plus size={16} aria-hidden /> {R.add}</Button>
      </div>
      {list.length === 0 ? <EmptyView icon={RadioTower} title={T.tabs.radios} text={R.empty} /> : null}
      <ul className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3" data-testid="iptv-radios">
        {list.map((r) => {
          const p = probes[r.id];
          return (
            <li key={r.id}>
              <Card className={r.active ? "" : "opacity-70"}>
                <Card.Content className="flex flex-col gap-2 text-left">
                  <div className="flex items-start gap-3">
                    <ChannelAvatar name={r.name} logo={r.logo} size={44} />
                    <div className="min-w-0 flex-1">
                      <p className="truncate font-semibold">{r.name}</p>
                      <p className="truncate text-xs text-[var(--muted)]">{[r.genre, who(r)].filter(Boolean).join(" · ")}</p>
                      <div className="mt-1 flex flex-wrap gap-1">
                        <Chip size="sm" variant="soft">#{r.pos}</Chip>
                        {r.kids ? <Chip size="sm" variant="soft" color="accent"><Baby size={12} aria-hidden /> {R.kidsTag}</Chip> : null}
                        {!r.active ? <Chip size="sm" variant="soft">{R.hidden}</Chip> : null}
                      </div>
                    </div>
                  </div>
                  {p ? <p className={`text-xs ${p.ok ? "text-[var(--success)]" : "text-[var(--danger)]"}`} role="status" data-testid={`iptv-radio-probe-${r.id}`}>{probeText(p)}</p> : null}
                  <div className="flex flex-wrap items-center gap-1">
                    <Button size="sm" variant="secondary" isPending={probing === r.id} onPress={() => void probe(r)}>
                      <AudioLines size={14} aria-hidden /> {probing === r.id ? R.probing : R.probe}
                    </Button>
                    <span className="flex-1" />
                    <Button isIconOnly size="sm" variant="ghost" aria-label={`${r.active ? R.hide : R.show}: ${r.name}`} onPress={() => void toggle(r)}>{r.active ? <EyeOff size={14} /> : <Eye size={14} />}</Button>
                    <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.edit}: ${r.name}`} onPress={() => { setEditing(r); formState.open(); }}><Pencil size={14} /></Button>
                    <Button isIconOnly size="sm" variant="ghost" aria-label={`${T.remove}: ${r.name}`} onPress={() => { setTarget(r); removeState.open(); }}><Trash2 size={14} /></Button>
                  </div>
                </Card.Content>
              </Card>
            </li>
          );
        })}
      </ul>
      {formState.isOpen ? <RadioForm key={editing?.id ?? "new"} state={formState} api={api} catalog={catalog} editing={editing} next={next} onDone={() => { setProbes({}); void load(); }} /> : null}
      <Confirm state={removeState} title={R.removeTitle} body={target?.name ?? ""} action={T.remove} onConfirm={async () => {
        if (!target) return;
        await api.deleteRadio(target.id);
        toast.success(T.removed);
        void load();
      }} />
    </div>
  );
}
