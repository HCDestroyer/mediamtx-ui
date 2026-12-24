import { useCallback, useEffect, useState } from "react";
import {
  Alert, AlertDialog, Button, Card, Chip, FieldError, Input, Label, ListBox, Select, TextArea, TextField, toast,
} from "@heroui/react";
import { Copy, KeyRound, Network, Plus, Trash2 } from "lucide-react";
import { AgentError, type AgentClient } from "../core/agent/api";
import { copyText } from "../core/clipboard";
import { handshakeAge, isEndpoint, isIPv4Cidr, joinLink, looksLikeJoinCode, parseNetworkList, shortAge, shortBytes } from "../core/agent/tunnels";
import type { TunnelPeer, TunnelRemoteConfig, TunnelSiteKind, TunnelView } from "../core/agent/types";
import { usePrefs } from "../store/prefs";
import { fmt, t } from "../i18n/es";
import { QrImage } from "./QrImage";

const KINDS: TunnelSiteKind[] = ["nodo", "mikrotik", "linux"];

const problemText = (e: unknown): string => (e instanceof AgentError && e.detail) || t.tunnels.failed;

/** Copyable block for configurations and commands. */
function CopyBlock({ text, label }: { text: string; label: string }) {
  return (
    <div className="flex flex-col gap-1">
      <pre aria-label={label} className="max-h-60 overflow-auto whitespace-pre-wrap break-all rounded-xl bg-[var(--surface-secondary)] p-3 font-mono text-xs">{text}</pre>
      <div>
        <Button
          size="sm"
          variant="secondary"
          onPress={async () => ((await copyText(text)) ? toast.success(t.tunnels.copied) : toast.danger(t.tunnels.copyFailed))}
        >
          <Copy size={14} aria-hidden />
          {t.tunnels.copy}
        </Button>
      </div>
    </div>
  );
}

/** Up/down chip, last handshake and traffic of one peer. */
function PeerStatus({ peer, waiting }: { peer: TunnelPeer; waiting?: boolean }) {
  const age = handshakeAge(peer.lastHandshake, Math.floor(Date.now() / 1000));
  return (
    <div className="flex flex-col gap-1 text-xs text-[var(--muted)]">
      <div className="flex flex-wrap items-center gap-2">
        <Chip size="sm" variant="soft" color={peer.up ? "success" : waiting ? "warning" : "default"}>
          {peer.up ? t.tunnels.up : waiting ? t.tunnels.waiting : t.tunnels.down}
        </Chip>
        <span>{age === null ? t.tunnels.noHandshake : fmt(t.tunnels.handshake, { age: shortAge(age) })}</span>
        {peer.endpoint ? <span className="font-mono">{peer.endpoint}</span> : null}
      </div>
      <span>
        {fmt(t.tunnels.traffic, { rx: peer.rxMbps.toFixed(1), tx: peer.txMbps.toFixed(1), total: shortBytes(peer.rxBytes + peer.txBytes) })}
      </span>
    </div>
  );
}

/** The configuration of a remote, shown once because it holds its private key or join code. */
function RemoteConfigPanel({ name, config, onDone }: { name: string; config: TunnelRemoteConfig; onDone: () => void }) {
  const how = config.kind === "nodo" ? t.tunnels.configNodo : config.kind === "mikrotik" ? t.tunnels.configMikrotik : t.tunnels.configLinux;
  return (
    <div className="flex flex-col gap-3 rounded-2xl border border-[var(--border)] p-3" data-testid="tunnel-config">
      <p className="font-semibold">{fmt(t.tunnels.configTitle, { name })}</p>
      <Alert status="warning">
        <Alert.Content>
          <Alert.Description>{t.tunnels.configOnce}</Alert.Description>
        </Alert.Content>
      </Alert>
      {config.warning ? (
        <Alert status="warning">
          <Alert.Content>
            {/* The agent's only warning: the address in the configuration is private (behind NAT). */}
            <Alert.Description>{t.tunnels.endpointPrivate}</Alert.Description>
          </Alert.Content>
        </Alert>
      ) : null}
      <p className="text-sm">{how}</p>
      <CopyBlock text={config.text} label={fmt(t.tunnels.configTitle, { name })} />
      {config.kind === "nodo" ? (
        <div className="flex flex-wrap items-center gap-4">
          <QrImage text={joinLink(config.text)} label={t.tunnels.configQr} testId="tunnel-qr" large />
          <p className="min-w-0 flex-1 basis-52 text-sm">{t.tunnels.configPhone}</p>
        </div>
      ) : null}
      <div>
        <Button size="sm" onPress={onDone}>{t.tunnels.done}</Button>
      </div>
    </div>
  );
}

interface Pending {
  text: string;
  run: () => Promise<void>;
}

/** Túneles: WireGuard between this node and other sites, set up with as little typing as possible. */
export function TunnelsCard({ client }: { client: AgentClient }) {
  const pollMs = usePrefs((s) => s.pollIntervalMs);
  const [view, setView] = useState<TunnelView | null>(null);
  const [busy, setBusy] = useState(false);
  const [confirm, setConfirm] = useState<Pending | null>(null);
  const [shown, setShown] = useState<{ name: string; config: TunnelRemoteConfig } | null>(null);
  // Server settings.
  const [endpoint, setEndpoint] = useState("");
  const [port, setPort] = useState("");
  const [address, setAddress] = useState("");
  const [networks, setNetworks] = useState("");
  // New site.
  const [siteName, setSiteName] = useState("");
  const [siteKind, setSiteKind] = useState<TunnelSiteKind>("nodo");
  const [siteNets, setSiteNets] = useState("");
  // Client.
  const [code, setCode] = useState("");
  const [announce, setAnnounce] = useState("");
  const [announceTouched, setAnnounceTouched] = useState(false);

  const fill = useCallback((v: TunnelView) => {
    setView(v);
    setEndpoint(v.endpoint ?? "");
    setPort(v.listenPort ? String(v.listenPort) : "");
    setAddress(v.address ?? "");
    setNetworks(v.networksAuto ? "" : (v.networks ?? []).join(", "));
    setAnnounce(v.server && !v.server.autoNets ? (v.server.announce ?? []).join(", ") : "");
    setAnnounceTouched(false);
  }, []);

  useEffect(() => {
    let live = true;
    client.tunnels().then((v) => live && fill(v), () => undefined);
    return () => {
      live = false;
    };
  }, [client, fill]);

  // Live counters: refresh the peers without touching what is being typed.
  useEffect(() => {
    if (!view || view.mode === "") return;
    const timer = window.setInterval(() => {
      client.tunnels().then(setView, () => undefined);
    }, pollMs);
    return () => window.clearInterval(timer);
  }, [client, pollMs, view?.mode]);

  // A client form starts with this host's networks so people see what will be announced.
  useEffect(() => {
    if (!view || view.mode !== "") return;
    let live = true;
    client.tunnelLocalNetworks().then((list) => live && !announceTouched && setAnnounce(list.join(", ")), () => undefined);
    return () => {
      live = false;
    };
  }, [client, view?.mode]);

  if (!view) return null;

  const act = async (work: () => Promise<TunnelView | void>, success: string) => {
    setBusy(true);
    try {
      const next = await work();
      if (next) fill(next);
      toast.success(success);
    } catch (e) {
      toast.danger(t.tunnels.failed, { description: problemText(e) });
    } finally {
      setBusy(false);
    }
  };

  const netsParsed = parseNetworkList(networks);
  const siteParsed = parseNetworkList(siteNets);
  const announceParsed = parseNetworkList(announce);
  const portNum = Number(port);
  const portBad = port.trim() !== "" && !(/^\d+$/.test(port.trim()) && portNum >= 1 && portNum <= 65535);
  const endpointBad = !isEndpoint(endpoint.trim());
  const addressBad = address.trim() !== "" && !isIPv4Cidr(address.trim());
  const nameBad = siteName.trim().length > 40;
  const codeBad = code.trim() !== "" && !looksLikeJoinCode(code);

  const saveServer = () =>
    act(
      () =>
        client.tunnelServer({
          endpoint: endpoint.trim(),
          ...(port.trim() ? { listenPort: portNum } : {}),
          ...(address.trim() ? { address: address.trim() } : {}),
          ...(networks.trim() ? { networks: netsParsed.networks } : {}),
        }),
      t.tunnels.saved,
    );

  const addSite = () =>
    act(async () => {
      const name = siteName.trim();
      const { site, config } = await client.tunnelAddSite({
        name,
        kind: siteKind,
        ...(siteKind !== "nodo" && siteParsed.networks.length ? { networks: siteParsed.networks } : {}),
      });
      setShown({ name: site.name, config });
      setSiteName("");
      setSiteNets("");
      return client.tunnels();
    }, t.tunnels.added);

  const disable = () =>
    setConfirm({
      text: view.mode === "server" ? t.tunnels.disableConfirmServer : t.tunnels.disableConfirmClient,
      run: () => act(() => client.tunnelDisable(), t.tunnels.disabled).then(() => setShown(null)),
    });

  return (
    <Card data-testid="tunnels-card">
      <Card.Header>
        <Card.Title>{t.tunnels.title}</Card.Title>
      </Card.Header>
      <Card.Content className="flex flex-col gap-4">
        <p className="text-sm text-[var(--muted)]">{t.tunnels.help}</p>

        {!view.available ? (
          <Alert status="warning">
            <Alert.Content>
              <Alert.Description>{fmt(t.tunnels.unavailable, { problem: view.problem ?? "" })}</Alert.Description>
            </Alert.Content>
          </Alert>
        ) : view.problem ? (
          <Alert status="danger">
            <Alert.Content>
              <Alert.Description>{fmt(t.tunnels.problem, { problem: view.problem })}</Alert.Description>
            </Alert.Content>
          </Alert>
        ) : null}

        {view.mode === "" ? (
          <>
            <p className="text-sm">{t.tunnels.off}</p>
            <div className="flex flex-col gap-2">
              {/* Port and network are optional: empty means the agent picks a free one. */}
              <div className="grid gap-3 sm:grid-cols-2">
                <TextField value={port} onChange={setPort} isInvalid={portBad}>
                  <Label>{t.tunnels.port}</Label>
                  <Input inputMode="numeric" placeholder={t.tunnels.auto} />
                  <FieldError>{t.tunnels.errors.port}</FieldError>
                </TextField>
                <TextField value={address} onChange={setAddress} isInvalid={addressBad}>
                  <Label>{t.tunnels.address}</Label>
                  <Input placeholder={t.tunnels.auto} />
                  <FieldError>{t.tunnels.errors.address}</FieldError>
                </TextField>
              </div>
              <div>
                <Button
                  onPress={() =>
                    void act(
                      () =>
                        client.tunnelServer({
                          ...(port.trim() ? { listenPort: portNum } : {}),
                          ...(address.trim() ? { address: address.trim() } : {}),
                        }),
                      t.tunnels.enabled,
                    )
                  }
                  isPending={busy}
                  isDisabled={!view.available || portBad || addressBad}
                >
                  <Network size={16} aria-hidden />
                  {t.tunnels.enableServer}
                </Button>
              </div>
              <p className="text-xs text-[var(--muted)]">{t.tunnels.enableServerHelp} {t.tunnels.enableOptionalHelp}</p>
            </div>
            <div className="flex flex-col gap-3 border-t border-[var(--border)] pt-4">
              <p className="font-semibold">{t.tunnels.join}</p>
              <p className="text-xs text-[var(--muted)]">{t.tunnels.joinHelp}</p>
              <TextField value={code} onChange={setCode} isInvalid={codeBad}>
                <Label>{t.tunnels.joinCode}</Label>
                <TextArea rows={3} spellCheck={false} className="font-mono text-xs" placeholder="nodo-wg1:…" autoComplete="off" />
                <FieldError>{t.tunnels.joinCodeBad}</FieldError>
              </TextField>
              <TextField
                value={announce}
                onChange={(v) => {
                  setAnnounce(v);
                  setAnnounceTouched(true);
                }}
                isInvalid={announceParsed.bad.length > 0}
              >
                <Label>{t.tunnels.announce}</Label>
                <Input placeholder="192.168.1.0/24" />
                <FieldError>{t.tunnels.errors.networks}</FieldError>
                <p className="text-xs text-[var(--muted)]">{t.tunnels.announceHelp}</p>
              </TextField>
              <div>
                <Button
                  onPress={() =>
                    void act(
                      () => client.tunnelJoin(code.trim(), announceTouched && announce.trim() ? announceParsed.networks : undefined),
                      t.tunnels.joined,
                    ).then(() => setCode(""))
                  }
                  isPending={busy}
                  isDisabled={!view.available || !code.trim() || codeBad || announceParsed.bad.length > 0}
                >
                  <KeyRound size={16} aria-hidden />
                  {t.tunnels.joinButton}
                </Button>
              </div>
            </div>
          </>
        ) : null}

        {view.mode === "server" ? (
          <>
            {view.endpointPrivate && !view.endpoint ? (
              <Alert status="warning">
                <Alert.Content>
                  <Alert.Description>{t.tunnels.endpointPrivate}</Alert.Description>
                </Alert.Content>
              </Alert>
            ) : null}
            <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-sm">
              <dt className="text-[var(--muted)]">{t.tunnels.address}</dt>
              <dd className="font-mono">{view.address}</dd>
              <dt className="text-[var(--muted)]">{t.tunnels.port}</dt>
              <dd className="font-mono">{view.listenPort}</dd>
              <dt className="text-[var(--muted)]">{t.tunnels.publicKey}</dt>
              <dd className="break-all font-mono text-xs">{view.publicKey}</dd>
              <dt className="text-[var(--muted)]">{t.tunnels.networks}</dt>
              <dd className="font-mono text-xs">
                {(view.networks ?? []).join(", ") || "—"}
                {view.networksAuto ? <span className="ml-2 font-sans text-[var(--muted)]">({t.tunnels.networksAuto})</span> : null}
              </dd>
            </dl>

            {view.portForward ? (
              <div className="flex flex-col gap-1">
                <p className="text-sm font-semibold">{t.tunnels.portForward}</p>
                <p className="text-xs text-[var(--muted)]">{t.tunnels.portForwardHelp}</p>
                <CopyBlock text={view.portForward} label={t.tunnels.portForward} />
              </div>
            ) : null}

            <details className="rounded-2xl border border-[var(--border)] p-3">
              <summary className="cursor-pointer text-sm font-semibold">{t.tunnels.settings}</summary>
              <div className="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2">
                <TextField value={endpoint} onChange={setEndpoint} isInvalid={endpointBad} className="sm:col-span-2">
                  <Label>{t.tunnels.endpoint}</Label>
                  <Input placeholder={view.endpointDetected ?? "vpn.example.com"} />
                  <FieldError>{t.tunnels.errors.endpoint}</FieldError>
                  <p className="text-xs text-[var(--muted)]">{fmt(t.tunnels.endpointHelp, { detected: view.endpointDetected ?? "—" })}</p>
                </TextField>
                <TextField value={port} onChange={setPort} isInvalid={portBad}>
                  <Label>{t.tunnels.port}</Label>
                  <Input inputMode="numeric" placeholder="51820" />
                  <FieldError>{t.tunnels.errors.port}</FieldError>
                </TextField>
                <TextField value={address} onChange={setAddress} isInvalid={addressBad}>
                  <Label>{t.tunnels.address}</Label>
                  <Input placeholder="10.255.0.1/24" />
                  <FieldError>{t.tunnels.errors.address}</FieldError>
                </TextField>
                <p className="-mt-2 text-xs text-[var(--muted)] sm:col-span-2">{t.tunnels.addressHelp}</p>
                <TextField value={networks} onChange={setNetworks} isInvalid={netsParsed.bad.length > 0} className="sm:col-span-2">
                  <Label>{t.tunnels.networks}</Label>
                  <Input placeholder={(view.networks ?? []).join(", ") || "192.168.1.0/24"} />
                  <FieldError>{t.tunnels.errors.networks}</FieldError>
                  <p className="text-xs text-[var(--muted)]">{t.tunnels.networksHelp}</p>
                </TextField>
              </div>
              <div className="mt-3">
                <Button size="sm" onPress={() => void saveServer()} isPending={busy} isDisabled={portBad || endpointBad || addressBad || netsParsed.bad.length > 0}>
                  {t.tunnels.saveSettings}
                </Button>
              </div>
            </details>

            {shown ? <RemoteConfigPanel name={shown.name} config={shown.config} onDone={() => setShown(null)} /> : null}

            <div className="flex flex-col gap-2">
              <p className="font-semibold">{t.tunnels.sites}</p>
              {(view.sites ?? []).length === 0 ? <p className="text-sm text-[var(--muted)]">{t.tunnels.noSites}</p> : null}
              {(view.sites ?? []).map((site) => (
                <div key={site.id} className="flex flex-col gap-2 rounded-2xl border border-[var(--border)] p-3" data-testid="tunnel-site">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-semibold">{site.name}</span>
                    <span className="text-xs text-[var(--muted)]">{t.tunnels.kinds[site.kind]}</span>
                    <span className="font-mono text-xs">{site.tunnelIP}</span>
                    <div className="ml-auto flex gap-1">
                      <Button
                        size="sm"
                        variant="secondary"
                        isDisabled={busy}
                        onPress={() =>
                          setConfirm({
                            text: fmt(t.tunnels.regenerateConfirm, { name: site.name }),
                            run: () =>
                              act(async () => {
                                setShown({ name: site.name, config: await client.tunnelRegenerate(site.id) });
                                return client.tunnels();
                              }, t.tunnels.regenerate),
                          })
                        }
                      >
                        <KeyRound size={14} aria-hidden />
                        {t.tunnels.regenerate}
                      </Button>
                      <Button
                        size="sm"
                        variant="danger-soft"
                        isDisabled={busy}
                        aria-label={`${t.tunnels.remove} ${site.name}`}
                        onPress={() =>
                          setConfirm({
                            text: fmt(t.tunnels.removeConfirm, { name: site.name }),
                            run: () => act(() => client.tunnelRemoveSite(site.id), t.tunnels.removed),
                          })
                        }
                      >
                        <Trash2 size={14} aria-hidden />
                      </Button>
                    </div>
                  </div>
                  {site.networks?.length ? <p className="font-mono text-xs">{site.networks.join(", ")}</p> : null}
                  <PeerStatus peer={site} waiting={!site.registered} />
                  {site.notice ? <p className="text-xs text-[var(--warning)]">{site.notice}</p> : null}
                </div>
              ))}
            </div>

            <div className="flex flex-col gap-3 border-t border-[var(--border)] pt-4">
              <p className="font-semibold">{t.tunnels.addSite}</p>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <TextField value={siteName} onChange={setSiteName} isInvalid={nameBad}>
                  <Label>{t.tunnels.siteName}</Label>
                  <Input placeholder="Sede Norte" maxLength={40} />
                  <FieldError>{t.tunnels.errors.name}</FieldError>
                </TextField>
                <Select selectedKey={siteKind} onSelectionChange={(key) => setSiteKind(String(key) as TunnelSiteKind)} aria-label={t.tunnels.siteKind}>
                  <Label>{t.tunnels.siteKind}</Label>
                  <Select.Trigger>
                    <Select.Value />
                    <Select.Indicator />
                  </Select.Trigger>
                  <Select.Popover>
                    <ListBox>
                      {KINDS.map((kind) => (
                        <ListBox.Item key={kind} id={kind} textValue={t.tunnels.kinds[kind]}>
                          {t.tunnels.kinds[kind]}
                          <ListBox.ItemIndicator />
                        </ListBox.Item>
                      ))}
                    </ListBox>
                  </Select.Popover>
                </Select>
                {siteKind !== "nodo" ? (
                  <TextField value={siteNets} onChange={setSiteNets} isInvalid={siteParsed.bad.length > 0} className="sm:col-span-2">
                    <Label>{t.tunnels.siteNetworks}</Label>
                    <Input placeholder="192.168.88.0/24" />
                    <FieldError>{t.tunnels.errors.networks}</FieldError>
                    <p className="text-xs text-[var(--muted)]">{t.tunnels.siteNetworksHelp}</p>
                  </TextField>
                ) : null}
              </div>
              <div>
                <Button onPress={() => void addSite()} isPending={busy} isDisabled={!siteName.trim() || nameBad || siteParsed.bad.length > 0}>
                  <Plus size={16} aria-hidden />
                  {t.tunnels.addSite}
                </Button>
              </div>
            </div>
          </>
        ) : null}

        {view.mode === "client" && view.server ? (
          <>
            <div className="flex flex-col gap-2 rounded-2xl border border-[var(--border)] p-3">
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-semibold">{t.tunnels.serverPeer}</span>
                <span className="font-mono text-xs">{view.address}</span>
              </div>
              <PeerStatus peer={view.server} waiting={!view.server.registered} />
              <p className="text-xs">
                <span className="text-[var(--muted)]">{t.tunnels.routed}: </span>
                <span className="font-mono">{view.server.allowed.join(", ")}</span>
              </p>
              {view.server.notice ? <p className="text-xs text-[var(--warning)]">{view.server.notice}</p> : null}
            </div>
            <TextField value={announce} onChange={setAnnounce} isInvalid={announceParsed.bad.length > 0}>
              <Label>{t.tunnels.announce}</Label>
              <Input placeholder={(view.server.announce ?? []).join(", ") || "192.168.1.0/24"} />
              <FieldError>{t.tunnels.errors.networks}</FieldError>
              <p className="text-xs text-[var(--muted)]">
                {t.tunnels.announceHelp} {view.server.autoNets ? `(${t.tunnels.networksAuto}: ${(view.server.announce ?? []).join(", ") || "—"})` : null}
              </p>
            </TextField>
            <div className="flex flex-wrap gap-2">
              <Button
                size="sm"
                onPress={() => void act(() => client.tunnelAnnounce(announce.trim() ? announceParsed.networks : null), t.tunnels.saved)}
                isPending={busy}
                isDisabled={announceParsed.bad.length > 0}
              >
                {t.tunnels.saveAnnounce}
              </Button>
              {!view.server.autoNets ? (
                <Button size="sm" variant="secondary" onPress={() => void act(() => client.tunnelAnnounce(null), t.tunnels.saved)} isDisabled={busy}>
                  {t.tunnels.useDetected}
                </Button>
              ) : null}
            </div>
          </>
        ) : null}

        {view.mode !== "" ? (
          <div className="border-t border-[var(--border)] pt-4">
            <Button variant="danger-soft" onPress={disable} isDisabled={busy}>
              {t.tunnels.disable}
            </Button>
          </div>
        ) : null}
      </Card.Content>

      <AlertDialog isOpen={confirm !== null} onOpenChange={(open) => !open && setConfirm(null)}>
        <AlertDialog.Backdrop>
          <AlertDialog.Container>
            <AlertDialog.Dialog>
              <AlertDialog.Header>
                <AlertDialog.Icon status="danger" />
                <AlertDialog.Heading>{t.tunnels.title}</AlertDialog.Heading>
              </AlertDialog.Header>
              <AlertDialog.Body>
                <p>{confirm?.text}</p>
              </AlertDialog.Body>
              <AlertDialog.Footer>
                <Button variant="tertiary" onPress={() => setConfirm(null)}>{t.edit.cancel}</Button>
                <Button
                  variant="danger"
                  isPending={busy}
                  onPress={() => {
                    const pending = confirm;
                    setConfirm(null);
                    if (pending) void pending.run();
                  }}
                >
                  {t.tunnels.confirm}
                </Button>
              </AlertDialog.Footer>
            </AlertDialog.Dialog>
          </AlertDialog.Container>
        </AlertDialog.Backdrop>
      </AlertDialog>
    </Card>
  );
}
