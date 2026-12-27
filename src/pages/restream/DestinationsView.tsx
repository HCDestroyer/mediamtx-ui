import { useState } from "react";
import { Button, Card, toast, useOverlayState } from "@heroui/react";
import { Link2, Pencil, Plus, Settings2, Trash2, Unplug, UserRound, UsersRound } from "lucide-react";
import { RowMenu } from "../../components/RowMenu";
import { EmptyView } from "../../components/StateViews";
import { AgentError } from "../../core/agent/api";
import { PLATFORMS, platformOf, type RestreamAccount, type RestreamApi, type RestreamDestination, type RestreamOverview } from "../../core/agent/restream";
import { fmt } from "../../i18n/es";
import { Confirm } from "../radio/common";
import { AppsOverlay, ConnectOverlay } from "./Accounts";
import { DestinationForm } from "./DestinationForm";
import { ForeignCard, LendOverlay } from "./Lending";
import { PlatformTile, X, sayError } from "./common";

const D = X.destinations;

export function DestinationsView({ api, overview, reload, isAdmin }: { api: RestreamApi; overview: RestreamOverview; reload: () => void; isAdmin: boolean }) {
  const [form, setForm] = useState<{ destination: RestreamDestination | null } | null>(null);
  const [connecting, setConnecting] = useState("");
  const [lending, setLending] = useState<RestreamDestination | null>(null);
  const apps = useOverlayState();
  const del = useOverlayState();
  const cut = useOverlayState();
  const [target, setTarget] = useState<RestreamDestination | null>(null);
  const [account, setAccount] = useState<RestreamAccount | null>(null);
  const { list, ready } = overview.accounts;

  const act = async (run: () => Promise<unknown>, said: string, busy: string) => {
    try {
      await run();
      toast.success(said);
      reload();
    } catch (e) {
      if (e instanceof AgentError && e.status === 409) toast.danger(busy);
      else sayError(e);
    }
  };
  const add = <Button variant="primary" onPress={() => setForm({ destination: null })} data-testid="restream-add-destination"><Plus size={16} aria-hidden /> {D.add}</Button>;
  const linkable = PLATFORMS.filter((p) => p.account);
  return (
    <div className="flex flex-col gap-6">
      <section className="flex flex-col gap-4">
        <div className="flex flex-wrap items-center justify-between gap-2"><h2 className="text-lg font-semibold">{D.list}</h2>{overview.destinations.length ? add : null}</div>
        {overview.destinations.length === 0 ? <EmptyView icon={Link2} title={D.empty} text={D.emptyHint} action={add} /> : (
          <ul className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3" data-testid="restream-destination-list">
            {overview.destinations.map((d) => {
              const a = list.find((x) => x.id === d.account);
              return (
                <li key={d.id}>
                  <Card className="h-full">
                    <Card.Content className="flex h-full flex-col gap-3">
                      <div className="flex items-start gap-3">
                        <PlatformTile platform={d.platform} size={38} />
                        <div className="min-w-0 flex-1">
                          <h3 className="break-words font-semibold">{d.name}</h3>
                          <p className="text-sm text-[var(--muted)]">{platformOf(d.platform).label} · {d.usedBy.length + (d.others ?? 0) ? fmt(D.used, { n: d.usedBy.length + (d.others ?? 0) }) : D.unused}</p>
                        </div>
                      </div>
                      <div className="flex flex-col gap-1 text-sm text-[var(--muted)]">
                        {d.owner ? <p className="flex items-start gap-1.5"><UserRound size={15} aria-hidden className="mt-0.5 shrink-0" /> <span className="min-w-0 break-words">{fmt(X.lending.lentBy, { user: d.owner })}</span></p> : d.account ? <p className={a?.broken ? "text-[var(--danger)]" : ""}>{fmt(D.byAccount, { name: a?.name ?? "—" })}{a?.broken ? ` · ${D.broken}` : ""}</p> : (
                          <>
                            <p className="break-all">{d.url}</p>
                            <p>{d.keyHint ? fmt(D.byKey, { hint: d.keyHint }) : d.hasKey ? D.keySaved : D.noKey}</p>
                          </>
                        )}
                        {d.crosspost?.length ? <p className="break-words">{fmt(D.crosspost, { pages: d.crosspost.map((p) => p.name).join(", ") })}</p> : null}
                        {d.shared?.length ? <p className="flex items-start gap-1.5"><UsersRound size={15} aria-hidden className="mt-0.5 shrink-0" /> <span className="min-w-0 break-words">{fmt(X.lending.lentTo, { users: d.shared.join(", ") })}</span></p> : null}
                      </div>
                      {d.owner ? null : <div className="mt-auto flex flex-wrap items-center gap-2">
                        <Button size="sm" variant="secondary" aria-label={`${X.edit} ${d.name}`} onPress={() => setForm({ destination: d })} data-testid="restream-destination-edit"><Pencil size={14} aria-hidden /> {X.edit}</Button>
                        <Button size="sm" variant="ghost" aria-label={`${X.lending.action} ${d.name}`} onPress={() => setLending(d)} data-testid="restream-lend"><UsersRound size={14} aria-hidden /> {X.lending.action}</Button>
                        <Button size="sm" variant="ghost" isIconOnly className="ml-auto" aria-label={`${X.remove} ${d.name}`} onPress={() => { setTarget(d); del.open(); }}><Trash2 size={15} aria-hidden /></Button>
                      </div>}
                    </Card.Content>
                  </Card>
                </li>
              );
            })}
          </ul>
        )}
      </section>

      <Card data-testid="restream-accounts">
        <Card.Header className="flex flex-row flex-wrap items-center justify-between gap-2">
          <Card.Title>{D.accounts}</Card.Title>
          {isAdmin ? <Button size="sm" variant="ghost" onPress={apps.open} data-testid="restream-apps"><Settings2 size={14} aria-hidden /> {D.setApp}</Button> : null}
        </Card.Header>
        <Card.Content className="flex flex-col gap-4">
          <p className="max-w-3xl text-sm text-[var(--muted)]">{D.accountsHelp} {X.lending.accountHelp}</p>
          {list.length ? (
            <ul className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3">
              {list.map((a) => (
                <li key={a.id} className="flex items-center gap-3 rounded-2xl border border-[var(--border)] px-4 py-3">
                  <PlatformTile platform={a.platform} />
                  <div className="min-w-0 flex-1">
                    <p className="break-words text-sm font-medium">{a.name}</p>
                    <p className={`text-xs ${a.broken ? "text-[var(--danger)]" : "text-[var(--muted)]"}`}>{a.broken ? D.broken : platformOf(a.platform).label}</p>
                  </div>
                  <RowMenu label={`${X.more}: ${a.name}`} actions={[
                    { id: "again", label: D.reconnect, icon: Link2, onAction: () => setConnecting(a.platform) },
                    { id: "cut", label: D.disconnect, icon: Unplug, danger: true, onAction: () => { setAccount(a); cut.open(); } },
                  ]} />
                </li>
              ))}
            </ul>
          ) : <p className="text-sm">{D.noAccounts}</p>}
          <div className="flex flex-wrap gap-2">
            {linkable.map((p) => (
              <Button key={p.id} variant="secondary" onPress={() => { if (ready.includes(p.id) || p.id === "facebook") setConnecting(p.id); else if (isAdmin) apps.open(); else toast.warning(fmt(D.needsApp, { platform: p.label }), { description: D.askAdmin }); }}>
                <PlatformTile platform={p.id} size={20} /> {fmt(D.connect, { platform: p.label })}
              </Button>
            ))}
          </div>
        </Card.Content>
      </Card>

      <ForeignCard api={api} list={overview.foreign ?? []} reload={reload} />

      {lending ? <LendOverlay api={api} destination={lending} onClose={() => setLending(null)} onSaved={reload} /> : null}
      {form ? <DestinationForm api={api} overview={overview} destination={form.destination} onClose={() => setForm(null)} onSaved={reload} /> : null}
      {connecting ? <ConnectOverlay api={api} platform={connecting} ready={ready.includes(connecting)} onClose={() => setConnecting("")} onDone={reload} /> : null}
      {apps.isOpen ? <AppsOverlay api={api} state={apps} onSaved={reload} /> : null}
      <Confirm state={del} title={fmt(D.removeTitle, { name: target?.name ?? "" })} body={D.removeBody} action={X.remove}
        onConfirm={() => { if (target) void act(() => api.removeDestination(target.id), D.removed, D.inUse); }} />
      <Confirm state={cut} title={fmt(D.disconnectTitle, { name: account?.name ?? "" })} body={D.disconnectBody} action={D.disconnect}
        onConfirm={() => { if (account) void act(() => api.removeAccount(account.id), D.disconnected, D.accountInUse); }} />
    </div>
  );
}
