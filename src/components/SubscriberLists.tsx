import { useEffect, useState } from "react";
import { Button, ToggleButton, toast, type UseOverlayStateReturn } from "@heroui/react";
import { Copy, Download, KeyRound, RefreshCw } from "lucide-react";
import type { IptvApi, ListLinks } from "../core/agent/iptv";
import { copyText } from "../core/clipboard";
import { fmt, t } from "../i18n/es";
import { Choice } from "./Choice";
import { ResponsiveOverlay } from "./ResponsiveOverlay";

const S = t.iptv.lists;

function save(name: string, text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: "audio/x-mpegurl;charset=utf-8" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 2000);
}

function CopyRow({ label, value, mono = true }: { label: string; value: string; mono?: boolean }) {
  return (
    <div className="flex min-w-0 items-center gap-2 rounded-xl bg-[var(--surface)] px-3 py-2">
      <div className="min-w-0 flex-1">
        <p className="text-xs font-semibold text-[var(--muted)]">{label}</p>
        <p className={`truncate text-sm ${mono ? "font-mono" : ""}`} title={value}>{value}</p>
      </div>
      <Button isIconOnly size="sm" variant="ghost" aria-label={fmt(S.copyOf, { what: label })}
        onPress={() => void copyText(value).then((ok) => (ok ? toast.success(S.copied, { description: label }) : toast.danger(S.copyFailed)))}>
        <Copy size={14} aria-hidden />
      </Button>
    </div>
  );
}

/**
 * A subscriber's playlists: download the file (M3U plus or plain), copy the links for a player, and change the list
 * key when a list leaked. The key plays in place of the password, so nobody needs to know it.
 */
export function SubscriberLists({ state, api, id, name }: { state: UseOverlayStateReturn; api: IptvApi; id: number; name: string }) {
  const [links, setLinks] = useState<ListLinks | null>(null);
  const [failed, setFailed] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState("");
  const [origin, setOrigin] = useState(0);
  useEffect(() => { api.lists(id, origin).then(setLinks, () => setFailed(true)); }, [api, id, origin]);

  const download = async (type: "m3u_plus" | "m3u", output: "ts" | "m3u8") => {
    setBusy(`${type}-${output}`);
    try {
      save(`${name}${type === "m3u" ? "-simple" : ""}${output === "m3u8" ? "-hls" : ""}.m3u`, await api.listFile(id, type, output, origin));
    } catch {
      toast.danger(S.failed);
    } finally {
      setBusy("");
    }
  };
  const rotate = async () => {
    setBusy("rotate");
    try {
      setLinks(await api.rotateListKey(id, origin));
      setConfirm(false);
      toast.success(S.rotated);
    } catch {
      toast.danger(S.failed);
    } finally {
      setBusy("");
    }
  };
  const group = "flex min-w-0 flex-col gap-2 rounded-2xl border border-[var(--border)] bg-[var(--surface-secondary)] p-3";

  return (
    <ResponsiveOverlay state={state} size="xl" title={fmt(S.title, { name })} footer={null}>
      {failed ? <p className="text-sm text-[var(--danger)]">{S.failed}</p> : !links ? <p className="text-sm text-[var(--muted)]">…</p> : (
        <div className="flex min-w-0 flex-col gap-4" data-testid="subscriber-lists">
          <p className="text-sm text-[var(--muted)]">{S.intro}</p>
          {links.origins.length > 1 ? (
            <section className={group}>
              <h3 className="px-1 text-sm font-semibold">{S.origin}</h3>
              <Choice aria-label={S.origin} value={String(origin)} onChange={(v) => setOrigin(Number(v))} isDetached className="flex w-full flex-wrap justify-start gap-1.5">
                {links.origins.map((o, i) => (
                  <ToggleButton key={o} id={String(i)}
                    className={`plain min-w-0 max-w-full truncate rounded-xl border px-3 py-1.5 font-mono text-xs ${origin === i
                      ? "border-[var(--accent)] bg-[color-mix(in_oklab,var(--accent)_12%,var(--surface))] font-semibold" : "border-[var(--border)] bg-[var(--surface)] text-[var(--muted)]"}`}>
                    {o}
                  </ToggleButton>
                ))}
              </Choice>
              <p className="px-1 text-xs text-[var(--muted)]">{S.originHelp}</p>
            </section>
          ) : (
            <p className="text-xs text-[var(--muted)]">{S.originNone}</p>
          )}
          <section className={group}>
            <h3 className="px-1 text-sm font-semibold">{S.download}</h3>
            <div className="grid gap-2 sm:grid-cols-3">
              <Button variant="primary" isPending={busy === "m3u_plus-ts"} onPress={() => void download("m3u_plus", "ts")}><Download size={15} aria-hidden /> {S.plus}</Button>
              <Button variant="secondary" isPending={busy === "m3u-ts"} onPress={() => void download("m3u", "ts")}><Download size={15} aria-hidden /> {S.simple}</Button>
              <Button variant="secondary" isPending={busy === "m3u_plus-m3u8"} onPress={() => void download("m3u_plus", "m3u8")}><Download size={15} aria-hidden /> {S.hlsFile}</Button>
            </div>
            <p className="px-1 text-xs text-[var(--muted)]">{S.downloadHelp}</p>
          </section>
          <section className={group}>
            <h3 className="px-1 text-sm font-semibold">{S.forPlayer}</h3>
            <CopyRow label={S.server} value={links.server} />
            <div className="grid gap-2 sm:grid-cols-2">
              <CopyRow label={S.user} value={links.username} />
              <CopyRow label={S.key} value={links.key} />
            </div>
            <p className="px-1 text-xs text-[var(--muted)]">{S.keyHelp}</p>
          </section>
          <section className={group}>
            <h3 className="px-1 text-sm font-semibold">{S.links}</h3>
            <CopyRow label={S.plus} value={links.m3uPlus} />
            <CopyRow label={S.simple} value={links.m3u} />
            <CopyRow label={S.hlsFile} value={links.hls} />
            <CopyRow label={S.epg} value={links.epg} />
          </section>
          <section className="flex min-w-0 flex-wrap items-center gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-3">
            <KeyRound size={18} aria-hidden className="shrink-0 text-[var(--warning)]" />
            <p className="min-w-0 flex-1 basis-56 text-xs text-[var(--muted)]">{confirm ? S.rotateConfirm : S.rotateHelp}</p>
            {confirm ? (
              <span className="flex gap-2">
                <Button size="sm" variant="ghost" onPress={() => setConfirm(false)}>{t.iptv.cancel}</Button>
                <Button size="sm" variant="danger" isPending={busy === "rotate"} onPress={() => void rotate()}><RefreshCw size={14} aria-hidden /> {S.rotate}</Button>
              </span>
            ) : <Button size="sm" variant="secondary" onPress={() => setConfirm(true)}><RefreshCw size={14} aria-hidden /> {S.rotate}</Button>}
          </section>
        </div>
      )}
    </ResponsiveOverlay>
  );
}
