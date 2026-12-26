import { useState } from "react";
import { Button, Card, Chip, ToggleButton, toast, type UseOverlayStateReturn } from "@heroui/react";
import { Copy } from "lucide-react";
import { copyText } from "../core/clipboard";
import { buildPublishUrls, buildReadUrls, hostOf, type UrlEntry, type UrlProtocol } from "../core/mediamtx/urls";
import { useActiveServer } from "../hooks/useActiveConnection";
import { fmt, t } from "../i18n/es";
import { useChannels } from "../store/channels";
import { Choice } from "./Choice";
import { ResponsiveOverlay } from "./ResponsiveOverlay";

const R = t.routes;
/** The ones asked for the most first. */
const VIEW: UrlProtocol[] = ["hls", "webrtc", "rtsp", "srt", "rtmp"];
const SEND: UrlProtocol[] = ["rtmp", "srt", "rtsp", "webrtc"];
const sorted = (list: UrlEntry[], order: UrlProtocol[]) => order.flatMap((p) => list.filter((e) => e.protocol === p));

/** The addresses of a route on the server in use, to watch it and to send to it. */
export function useRouteUrls(name: string): { view: UrlEntry[]; send: UrlEntry[] } {
  const { connection } = useActiveServer();
  const ports = useChannels((s) => s.ports);
  const host = connection.active ? hostOf(connection.active.endpoint.apiUrl) : "";
  if (!ports || !host || !name) return { view: [], send: [] };
  return { view: sorted(buildReadUrls(host, name, ports), VIEW), send: sorted(buildPublishUrls(host, name, ports), SEND) };
}

export async function copyAddress(url: string) {
  if (await copyText(url)) toast.success(t.detail.copied, { description: url });
  else toast.danger(t.detail.copyFailed);
}

/** One line per protocol: its name, what it is good for and the address with its copy button. */
export function AddressList({ entries, sending }: { entries: UrlEntry[]; sending?: boolean }) {
  const about = (p: UrlProtocol) => (p === "rtmp" ? (sending ? R.sendRtmp : R.viewRtmp) : sending && p === "webrtc" ? R.sendWebrtc : R.about[p]);
  return (
    <ul className="divide-y divide-[var(--border)]" data-testid={sending ? "addresses-send" : "addresses-view"}>
      {entries.map((e) => (
        <li key={e.protocol} className="flex items-start gap-3 py-3 first:pt-0 last:pb-0" data-testid={`address-${e.protocol}`}>
          <div className="flex min-w-0 flex-1 flex-col gap-1">
            <p className="text-sm font-semibold">{e.label}</p>
            <p className="text-xs text-[var(--muted)]">{about(e.protocol)}</p>
            <code className="text-xs [overflow-wrap:anywhere]">{e.url}</code>
          </div>
          <Button isIconOnly size="sm" variant="secondary" aria-label={fmt(R.copy, { name: e.label })} onPress={() => void copyAddress(e.url)}><Copy size={15} aria-hidden /></Button>
        </li>
      ))}
    </ul>
  );
}

/** The addresses of a route. `fetched`: the server brings the signal, so there is nowhere to send it. */
export function AddressesCard({ name, fetched, live }: { name: string; fetched: boolean; live: boolean }) {
  const urls = useRouteUrls(name);
  const [side, setSide] = useState<"view" | "send">(fetched || live ? "view" : "send");
  return (
    <Card data-testid="route-addresses">
      <Card.Header><Card.Title>{R.addresses}</Card.Title></Card.Header>
      <Card.Content className="flex flex-col gap-4">
        <Choice value={side} onChange={setSide} size="sm" aria-label={R.addresses}>
          <ToggleButton id="view">{R.view}</ToggleButton>
          <ToggleButton id="send">{R.send}</ToggleButton>
        </Choice>
        {side === "send" && fetched ? <p className="text-sm text-[var(--muted)]">{R.notPushed}</p> : urls.view.length === 0 ? <p className="text-sm text-[var(--muted)]">{R.none}</p> : (
          <>
            <p className="text-sm text-[var(--muted)]">{side === "view" ? R.viewHelp : R.sendHelp}</p>
            <AddressList entries={urls[side]} sending={side === "send"} />
            <p className="text-xs text-[var(--muted)]">{R.login}</p>
          </>
        )}
      </Card.Content>
    </Card>
  );
}

/** What a route is and which protocol to use, with the ports of this server. */
export function RouteGuide({ state }: { state: UseOverlayStateReturn }) {
  const ports = useChannels((s) => s.ports);
  const label: Record<UrlProtocol, string> = { rtmp: "RTMP", srt: "SRT", rtsp: "RTSP", hls: "HLS", webrtc: "WebRTC" };
  return (
    <ResponsiveOverlay state={state} title={R.how} size="lg" cancel={false} footer={<Button variant="primary" onPress={state.close}>{R.understood}</Button>}>
      <div className="flex flex-col gap-6" data-testid="route-guide">
        <ol className="flex flex-col gap-4">
          {R.steps.map((s, i) => (
            <li key={s.title} className="flex gap-3">
              <span aria-hidden className="grid size-7 shrink-0 place-items-center rounded-full bg-[var(--accent-soft)] text-sm font-bold text-[var(--accent-soft-foreground)]">{i + 1}</span>
              <div className="min-w-0"><p className="font-semibold">{s.title}</p><p className="text-sm text-[var(--muted)]">{s.text}</p></div>
            </li>
          ))}
        </ol>
        <section className="flex flex-col gap-1">
          <h3 className="font-semibold">{R.protocols}</h3>
          <ul className="divide-y divide-[var(--border)]">
            {(["rtmp", "srt", "rtsp", "hls", "webrtc"] as const).map((p) => {
              const s = ports?.[p];
              const port = s ? (s.strict && s.securePort) || s.port : null;
              return (
                <li key={p} className="flex flex-col gap-1 py-3">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-semibold">{label[p]}</span>
                    {!s ? null : !s.enabled || !port ? <Chip size="sm" variant="soft" color="warning">{R.off}</Chip> : <Chip size="sm" variant="soft">{fmt(R.port, { port })}</Chip>}
                    {p === "hls" ? <Chip size="sm" variant="soft">{R.onlyView}</Chip> : null}
                  </div>
                  <p className="text-sm text-[var(--muted)]">{R.about[p]}</p>
                </li>
              );
            })}
          </ul>
        </section>
        <p className="text-sm text-[var(--muted)]">{R.services}</p>
      </div>
    </ResponsiveOverlay>
  );
}
