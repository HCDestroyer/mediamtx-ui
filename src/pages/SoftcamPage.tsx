import { useCallback, useEffect, useState, type FormEvent } from "react";
import { AlertDialog, Alert, Button, Card, Chip, FieldError, Form, Input, Label, TextField, toast, useOverlayState } from "@heroui/react";
import { Pencil, Plus, Trash2 } from "lucide-react";
import { AgentError } from "../core/agent/api";
import type { SoftcamServerInput, SoftcamServerPublic, SoftcamServerStatus, SoftcamState } from "../core/agent/types";
import { ResponsiveOverlay } from "../components/ResponsiveOverlay";
import { useActiveAgent } from "../hooks/useAgentClient";
import { fmt, t } from "../i18n/es";
import { ErrorView, LoadingView } from "../components/StateViews";
import { hrefFor } from "../router";

interface Draft {
  id: string; name: string; host: string; port: string; user: string; password: string; key: string;
}

const blank = (): Draft => ({ id: "", name: "", host: "", port: "", user: "", password: "", key: "" });

const fromServer = (s: SoftcamServerPublic): Draft => ({ id: s.id, name: s.name ?? "", host: s.host, port: String(s.port), user: s.user, password: "", key: "" });

/** The password and the key are sent only when typed: an empty field keeps the saved value on the agent. */
export function toInput(d: Draft): SoftcamServerInput {
  return {
    id: d.id.trim(),
    ...(d.name.trim() ? { name: d.name.trim() } : {}),
    host: d.host.trim(),
    port: Number.parseInt(d.port, 10) || 0,
    user: d.user.trim(),
    ...(d.password ? { password: d.password } : {}),
    ...(d.key.trim() ? { key: d.key.trim() } : {}),
  };
}

const keep = (s: SoftcamServerPublic): SoftcamServerInput => ({ id: s.id, ...(s.name ? { name: s.name } : {}), host: s.host, port: s.port, user: s.user });

const COLOR = { connecting: "warning", online: "success", offline: "default", denied: "danger" } as const;

function ServerForm({ state, initial, isNew, saved, onSave }: {
  state: ReturnType<typeof useOverlayState>; initial: Draft; isNew: boolean; saved?: SoftcamServerPublic; onSave: (d: Draft) => Promise<void>;
}) {
  const [d, setD] = useState(initial);
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const set = (k: keyof Draft) => (v: string) => setD((p) => ({ ...p, [k]: v }));
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setPending(true);
    setError("");
    try {
      await onSave(d);
      state.close();
    } catch (e) {
      setError(e instanceof AgentError && e.detail ? e.detail : t.softcam.failed);
      setPending(false);
    }
  };
  const ready = d.id.trim() && d.host.trim() && d.port.trim() && d.user.trim() && (d.password || saved?.hasPassword);
  return (
    <ResponsiveOverlay
      state={state}
      title={isNew ? t.softcam.add : t.softcam.edit}
      footer={
        <>
          <Button variant="primary" type="submit" form="softcam-form" isPending={pending} isDisabled={!ready}>{t.softcam.save}</Button>
        </>
      }
    >
      <Form id="softcam-form" onSubmit={submit} className="flex flex-col gap-3" validationBehavior="aria">
        {error ? <Alert status="danger"><Alert.Indicator /><Alert.Content><Alert.Description>{error}</Alert.Description></Alert.Content></Alert> : null}
        <div className="grid gap-3 sm:grid-cols-2">
          <TextField value={d.id} onChange={set("id")} isDisabled={!isNew} autoFocus={isNew}>
            <Label>{t.softcam.id}</Label>
            <Input autoCapitalize="none" autoCorrect="off" spellCheck={false} placeholder="principal" />
            <p className="text-xs text-[var(--muted)]">{t.softcam.idHelp}</p>
            <FieldError />
          </TextField>
          <TextField value={d.name} onChange={set("name")}><Label>{t.softcam.name}</Label><Input /></TextField>
          <TextField value={d.host} onChange={set("host")}><Label>{t.softcam.host}</Label><Input autoCapitalize="none" autoCorrect="off" spellCheck={false} placeholder="servidor.ejemplo.net" /></TextField>
          <TextField value={d.port} onChange={set("port")}><Label>{t.softcam.port}</Label><Input inputMode="numeric" placeholder="59002" /></TextField>
          <TextField value={d.user} onChange={set("user")}><Label>{t.softcam.user}</Label><Input autoCapitalize="none" autoCorrect="off" autoComplete="off" spellCheck={false} /></TextField>
          <TextField type="password" value={d.password} onChange={set("password")}>
            <Label>{t.softcam.password}</Label>
            <Input autoComplete="new-password" />
            {saved?.hasPassword ? <p className="text-xs text-[var(--muted)]">{t.softcam.passwordSaved}</p> : null}
          </TextField>
        </div>
        <TextField type="password" value={d.key} onChange={set("key")}>
          <Label>{t.softcam.key}</Label>
          <Input autoComplete="off" autoCapitalize="none" spellCheck={false} className="font-mono" />
          <p className="text-xs text-[var(--muted)]">{saved?.hasKey ? t.softcam.keySaved : t.softcam.keyHelp}</p>
        </TextField>
        <p className="text-xs text-[var(--muted)]">{t.softcam.secretsNote}</p>
      </Form>
    </ResponsiveOverlay>
  );
}

export default function SoftcamPage() {
  const { client } = useActiveAgent();
  const [data, setData] = useState<SoftcamState | null>(null);
  const [problem, setProblem] = useState<"forbidden" | "error" | null>(null);
  const [editing, setEditing] = useState<{ draft: Draft; isNew: boolean; saved?: SoftcamServerPublic } | null>(null);
  const [removing, setRemoving] = useState<SoftcamServerPublic | null>(null);
  const formState = useOverlayState();
  const removeState = useOverlayState();

  const load = useCallback(async () => {
    if (!client) return;
    try {
      setData(await client.softcam());
      setProblem(null);
    } catch (e) {
      setProblem(e instanceof AgentError && e.status === 403 ? "forbidden" : "error");
    }
  }, [client]);

  useEffect(() => {
    void load();
    const timer = window.setInterval(() => void load(), 4000);
    return () => window.clearInterval(timer);
  }, [load]);

  if (!client) {
    return <p className="text-sm text-[var(--muted)]">{t.softcam.noServer} <a className="underline" href={hrefFor({ name: "servers" })}>{t.play.noAgentAction}</a></p>;
  }

  const save = async (list: SoftcamServerInput[]) => {
    setData(await client.softcamSave(list));
  };
  const open = (draft: Draft, isNew: boolean, saved?: SoftcamServerPublic) => {
    setEditing({ draft, isNew, saved });
    formState.open();
  };
  const statusOf = (s: SoftcamServerPublic): SoftcamServerStatus | undefined => data?.status.find((x) => x.name === (s.name || s.id));

  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-4">
      <div className="flex flex-wrap items-end justify-between gap-2">
        <div>
          <h1 className="page-title">{t.softcam.title}</h1>
          <p className="text-sm text-[var(--muted)]">{t.softcam.subtitle}</p>
        </div>
        {problem === null ? <Button variant="primary" onPress={() => open(blank(), true)}><Plus size={16} aria-hidden /> {t.softcam.add}</Button> : null}
      </div>

      {problem && data === null ? <ErrorView title={problem === "forbidden" ? t.softcam.forbidden : t.softcam.loadFailed} kind={problem === "forbidden" ? "forbidden" : "offline"} onRetry={load} /> : null}
      {problem && data !== null ? <Alert status="warning"><Alert.Indicator /><Alert.Content><Alert.Description>{t.states.why.offline}</Alert.Description></Alert.Content></Alert> : null}
      {data === null && problem === null ? <LoadingView rows={3} /> : null}
      {data && data.servers.length === 0 ? <p className="py-6 text-center text-sm text-[var(--muted)]">{t.softcam.empty}</p> : null}

      <ul className="flex flex-col gap-2">
        {(data?.servers ?? []).map((s) => {
          const st = statusOf(s);
          const state = st?.state ?? "connecting";
          return (
            <li key={s.id} data-testid={`softcam-${s.id}`}>
              <Card>
                <Card.Content className="flex flex-wrap items-center gap-x-4 gap-y-2">
                  <div className="min-w-48 flex-1">
                    <div className="flex items-center gap-2">
                      <span className="font-semibold">{s.name || s.id}</span>
                      <Chip size="sm" variant="soft" color={COLOR[state]}>{t.softcam.state[state]}</Chip>
                    </div>
                    <p className="text-xs text-[var(--muted)]"><code>{s.host}:{s.port}</code> · {s.user}</p>
                    {st?.error ? <p className="text-xs text-[var(--danger)]">{st.error}</p> : null}
                    {st && state === "online" ? (
                      <p className="text-xs text-[var(--muted)]">
                        {st.cards?.length ? `${t.softcam.cards}: ${st.cards.map((c) => c.caid.toString(16).padStart(4, "0").toUpperCase()).join(", ")}` : t.softcam.noCards}
                        {" · "}{fmt(t.softcam.stats, { answers: st.answers, notFound: st.notFound, timeouts: st.timeouts })}
                        {st.lastMs ? ` · ${fmt(t.softcam.lastMs, { n: st.lastMs })}` : ""}
                      </p>
                    ) : null}
                  </div>
                  <div className="flex gap-1">
                    <Button isIconOnly size="sm" variant="ghost" aria-label={`${t.softcam.edit}: ${s.id}`} onPress={() => open(fromServer(s), false, s)}><Pencil size={14} /></Button>
                    <Button isIconOnly size="sm" variant="ghost" aria-label={`${t.softcam.remove}: ${s.id}`} onPress={() => { setRemoving(s); removeState.open(); }}><Trash2 size={14} /></Button>
                  </div>
                </Card.Content>
              </Card>
            </li>
          );
        })}
      </ul>

      {editing && formState.isOpen ? (
        <ServerForm
          key={editing.draft.id + String(editing.isNew)}
          state={formState}
          initial={editing.draft}
          isNew={editing.isNew}
          saved={editing.saved}
          onSave={async (draft) => {
            const others = (data?.servers ?? []).filter((s) => s.id !== draft.id).map(keep);
            await save(editing.isNew ? [...others, toInput(draft)] : (data?.servers ?? []).map((s) => (s.id === draft.id ? toInput(draft) : keep(s))));
            toast.success(t.softcam.saved);
          }}
        />
      ) : null}

      <AlertDialog isOpen={removeState.isOpen} onOpenChange={removeState.setOpen}>
        <AlertDialog.Backdrop>
          <AlertDialog.Container>
            <AlertDialog.Dialog>
              <AlertDialog.Header><AlertDialog.Heading>{t.softcam.removeTitle}</AlertDialog.Heading></AlertDialog.Header>
              <AlertDialog.Body>{fmt(t.softcam.removeBody, { name: removing?.name || removing?.id || "" })}</AlertDialog.Body>
              <AlertDialog.Footer>
                <Button variant="secondary" onPress={removeState.close}>{t.softcam.cancel}</Button>
                <Button variant="danger" onPress={async () => {
                  if (!removing) return;
                  try {
                    await save((data?.servers ?? []).filter((s) => s.id !== removing.id).map(keep));
                    toast.success(t.softcam.removed);
                  } catch {
                    toast.danger(t.softcam.failed);
                  }
                  removeState.close();
                }}>{t.softcam.remove}</Button>
              </AlertDialog.Footer>
            </AlertDialog.Dialog>
          </AlertDialog.Container>
        </AlertDialog.Backdrop>
      </AlertDialog>
    </div>
  );
}
