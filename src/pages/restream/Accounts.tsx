import { useCallback, useEffect, useRef, useState } from "react";
import { Button, Chip, Spinner, toast, useOverlayState } from "@heroui/react";
import { ExternalLink } from "lucide-react";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { SwitchField } from "../../components/SwitchField";
import { platformOf, type AppsView, type ConnectFlow, type RestreamAccount, type RestreamApi } from "../../core/agent/restream";
import { fmt } from "../../i18n/es";
import { Field, useLoad } from "../radio/common";
import { PlatformTile, X, errorText, sayError } from "./common";

const A = X.apps;
const N = X.connect;

/** Connects an account with a code: the person says yes at the platform, on any device, and never writes a password here. */
export function ConnectOverlay({ api, platform, ready, onClose, onDone }: { api: RestreamApi; platform: string; ready: boolean; onClose: () => void; onDone: () => void }) {
  const state = useOverlayState({ isOpen: true, onOpenChange: (open) => { if (!open) onClose(); } });
  const p = platformOf(platform);
  const [flow, setFlow] = useState<ConnectFlow | null>(null);
  const [problem, setProblem] = useState("");
  const [n, setN] = useState(0);
  const [byToken, setByToken] = useState(!ready);
  const [token, setToken] = useState("");
  const [saving, setSaving] = useState(false);
  const done = useRef((list: RestreamAccount[] | undefined) => {
    toast.success(fmt(N.done, { names: (list ?? []).map((a) => a.name).join(", ") }));
    onDone();
    onClose();
  });

  useEffect(() => {
    if (byToken) return;
    let live = true;
    let timer = 0;
    setFlow(null);
    setProblem("");
    const ask = async (f: ConnectFlow) => {
      try {
        const s = await api.connectState(f.id);
        if (!live) return;
        if (s.state === "done") done.current(s.accounts);
        else if (s.state === "expired") setProblem(N.expired);
        else timer = window.setTimeout(() => void ask(f), (f.every + 1) * 1000);
      } catch (e) {
        if (live) setProblem(errorText(e));
      }
    };
    api.connect(platform).then((f) => {
      if (!live) return;
      setFlow(f);
      timer = window.setTimeout(() => void ask(f), (f.every + 1) * 1000);
    }, (e) => { if (live) setProblem(errorText(e)); });
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
  }, [api, platform, n, byToken]);

  const useToken = async () => {
    setSaving(true);
    try {
      done.current((await api.connectToken(token.trim())).accounts);
    } catch (e) {
      sayError(e);
    } finally {
      setSaving(false);
    }
  };

  return (
    <ResponsiveOverlay state={state} title={fmt(N.title, { platform: p.label })}
      footer={byToken ? <Button variant="primary" isDisabled={!token.trim()} isPending={saving} onPress={() => void useToken()}>{N.tokenAction}</Button>
        : problem ? <Button variant="primary" onPress={() => setN((x) => x + 1)}>{N.again}</Button> : null}>
      <div className="flex flex-col gap-5" data-testid="restream-connect">
        {byToken ? (
          <>
            {!ready ? <p className="text-sm text-[var(--muted)]">{fmt(X.destinations.needsApp, { platform: p.label })}. {X.destinations.askAdmin}</p> : null}
            <Field label={N.tokenLabel} value={token} onChange={setToken} type="password" help={N.tokenHelp} />
          </>
        ) : problem ? <p role="alert" className="text-sm text-[var(--danger)]">{problem}</p> : !flow ? <Spinner aria-label={X.loading} /> : (
          <>
            <ol className="flex list-decimal flex-col gap-1.5 pl-5 text-sm">{N.steps.map((s) => <li key={s}>{s}</li>)}</ol>
            <a href={flow.url} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1.5 break-all font-medium hover:underline"><ExternalLink size={15} aria-hidden className="shrink-0" /> {flow.url}</a>
            <p className="rounded-2xl bg-[var(--surface-secondary)] py-5 text-center font-mono text-3xl font-bold tracking-widest" data-testid="restream-code">{flow.code}</p>
            <p role="status" className="flex items-center gap-2 text-sm text-[var(--muted)]"><Spinner size="sm" /> {N.waiting}</p>
          </>
        )}
        {platform === "facebook" && !byToken ? <Button size="sm" variant="ghost" className="self-start" onPress={() => setByToken(true)}>{N.token}</Button> : null}
      </div>
    </ResponsiveOverlay>
  );
}

/** The operator's own applications at Google and Meta. */
export function AppsOverlay({ api, state, onSaved }: { api: RestreamApi; state: ReturnType<typeof useOverlayState>; onSaved: () => void }) {
  const { data, error } = useLoad(useCallback(() => api.apps(), [api]));
  return (
    <ResponsiveOverlay state={state} size="xl" title={A.title} footer={null} cancel={X.back}>
      <div className="flex flex-col gap-6" data-testid="restream-apps-form">
        <p className="text-sm text-[var(--muted)]">{A.help}</p>
        {error ? <p className="text-sm text-[var(--danger)]">{errorText(error)}</p> : null}
        {data ? (["youtube", "facebook"] as const).map((p) => <AppFields key={p} platform={p} saved={data} api={api} onSaved={onSaved} />) : null}
      </div>
    </ResponsiveOverlay>
  );
}

function AppFields({ platform, saved, api, onSaved }: { platform: "youtube" | "facebook"; saved: AppsView; api: RestreamApi; onSaved: () => void }) {
  const [has, setHas] = useState(saved[platform]);
  const [id, setId] = useState(has.id);
  const [secret, setSecret] = useState("");
  const [cross, setCross] = useState(Boolean(has.crosspost));
  const [saving, setSaving] = useState(false);
  const save = async () => {
    setSaving(true);
    try {
      setHas((await api.saveApps({ [platform]: { id: id.trim(), ...(secret.trim() ? { secret: secret.trim() } : {}), ...(platform === "facebook" ? { crosspost: cross } : {}) } }))[platform]);
      setSecret("");
      toast.success(X.saved);
      onSaved();
    } catch (e) {
      sayError(e);
    } finally {
      setSaving(false);
    }
  };
  const ready = Boolean(has.id) && has.hasSecret;
  return (
    <section className="flex flex-col gap-4 rounded-2xl border border-[var(--border)] p-4">
      <h3 className="flex items-center gap-2 font-semibold"><PlatformTile platform={platform} size={26} /> {A[platform]} <Chip size="sm" variant="soft" color={ready ? "success" : "default"}>{ready ? A.ready : A.missing}</Chip></h3>
      <ol className="flex list-decimal flex-col gap-1 pl-5 text-sm text-[var(--muted)]">{A[`${platform}Steps`].map((s) => <li key={s}>{s}</li>)}</ol>
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <Field label={A.id} value={id} onChange={setId} />
        <Field label={A[`${platform}Secret`]} value={secret} onChange={setSecret} type="password" help={has.hasSecret && id.trim() === has.id ? A.secretKeep : undefined} />
      </div>
      {platform === "facebook" ? <SwitchField label={A.crosspost} help={A.crosspostHelp} isSelected={cross} onChange={setCross} /> : null}
      <Button variant="primary" className="self-start" isPending={saving} isDisabled={id.trim() === has.id && !secret.trim() && cross === Boolean(has.crosspost)} onPress={() => void save()}>{X.save}</Button>
    </section>
  );
}
