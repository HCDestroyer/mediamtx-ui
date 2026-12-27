import { useCallback, useState } from "react";
import { Alert, Button, Checkbox, Label, ToggleButton, toast, useOverlayState } from "@heroui/react";
import { Choice } from "../../components/Choice";
import { ResponsiveOverlay } from "../../components/ResponsiveOverlay";
import { SwitchField } from "../../components/SwitchField";
import { PLATFORMS, platformOf, type CrossPage, type RestreamApi, type RestreamDestination, type RestreamOverview } from "../../core/agent/restream";
import { fmt } from "../../i18n/es";
import { Field, useLoad } from "../radio/common";
import { Pick, PlatformTile, X, errorText, sayError } from "./common";

const D = X.destination;

/** The other pages that show the same live video. The ones chosen before stay in the list even when Facebook does not name them now. */
function Crosspost({ api, account, value, onChange }: { api: RestreamApi; account: string; value: CrossPage[]; onChange: (v: CrossPage[]) => void }) {
  const pages = useLoad(useCallback(() => api.accountPages(account), [api, account]));
  const all = [...(pages.data ?? []), ...value.filter((v) => !(pages.data ?? []).some((p) => p.id === v.id))];
  return (
    <fieldset className="flex flex-col gap-2 rounded-2xl border border-[var(--border)] p-4">
      <legend className="sr-only">{D.crosspost}</legend>
      <span className="text-sm font-semibold">{D.crosspost}</span>
      <p className="text-xs text-[var(--muted)]">{D.crosspostHelp}</p>
      {!pages.data && !pages.error ? <p role="status" className="text-sm text-[var(--muted)]">{D.crosspostLoading}</p> : null}
      {pages.error ? <p className="text-sm text-[var(--danger)]">{errorText(pages.error)}</p> : null}
      {pages.data && all.length === 0 ? <p className="text-sm">{D.crosspostNone}</p> : null}
      {all.map((p) => {
        const on = value.find((v) => v.id === p.id);
        return (
          <div key={p.id} className="flex flex-col gap-2 border-t border-[var(--border)] pt-2 first-of-type:border-0">
            <Checkbox isSelected={Boolean(on)} onChange={(v) => onChange(v ? [...value, { id: p.id, name: p.name, post: true }] : value.filter((x) => x.id !== p.id))}>
              <Checkbox.Content className="flex min-w-0 items-center gap-2 font-normal">
                <Checkbox.Control><Checkbox.Indicator /></Checkbox.Control>
                <span className="min-w-0 break-words text-sm">{p.name}</span>
              </Checkbox.Content>
            </Checkbox>
            {on ? <SwitchField className="pl-6" label={D.crosspostPost} isSelected={Boolean(on.post)} onChange={(post) => onChange(value.map((x) => (x.id === p.id ? { ...x, post } : x)))} /> : null}
          </div>
        );
      })}
      {all.length ? <p className="text-xs text-[var(--muted)]">{D.crosspostNext}</p> : null}
    </fieldset>
  );
}

export function DestinationForm({ api, overview, destination, onClose, onSaved }: {
  api: RestreamApi; overview: RestreamOverview; destination: RestreamDestination | null; onClose: () => void; onSaved: (d: RestreamDestination) => void;
}) {
  const state = useOverlayState({ isOpen: true, onOpenChange: (open) => { if (!open) onClose(); } });
  const accountsOf = (id: string) => overview.accounts.list.filter((a) => a.platform === id);
  const [platform, setPlatform] = useState(destination?.platform ?? "youtube");
  const [byAccount, setByAccount] = useState(destination ? Boolean(destination.account) : accountsOf("youtube").length > 0);
  const [account, setAccount] = useState(destination?.account ?? accountsOf("youtube")[0]?.id ?? "");
  const [name, setName] = useState(destination?.name ?? "");
  const [url, setUrl] = useState(destination?.url || platformOf(platform).url);
  const [key, setKey] = useState("");
  const [cross, setCross] = useState<CrossPage[]>(destination?.crosspost ?? []);
  const [tried, setTried] = useState(false);
  const [saving, setSaving] = useState(false);
  const p = platformOf(platform);
  const linked = Boolean(p.account) && byAccount;
  const moved = Boolean(destination?.hasKey) && url.trim() !== destination?.url;

  const choose = (id: string) => {
    const next = platformOf(id);
    const list = accountsOf(id);
    setPlatform(id);
    setByAccount(list.length > 0);
    setAccount(list[0]?.id ?? "");
    setCross([]);
    if (!url || url === p.url) setUrl(next.url);
  };
  const problem = linked
    ? (!account ? D.needs.account : "")
    : !/^(rtmps?|srt):\/\/\S+$/i.test(url.trim()) ? D.needs.url
      : p.id !== "custom" && !key.trim() && (!destination?.hasKey || moved) ? D.needs.key : "";
  const usedName = name.trim() || (linked ? overview.accounts.list.find((a) => a.id === account)?.name ?? "" : p.id === "custom" ? "" : p.label);

  const save = async () => {
    setTried(true);
    if (problem || !usedName) return;
    setSaving(true);
    try {
      const body = linked
        ? { name: usedName, platform, url: "", account, ...(platform === "facebook" ? { crosspost: cross } : {}) }
        : { name: usedName, platform, url: url.trim(), ...(key.trim() || moved ? { key: key.trim() } : {}) };
      const saved = destination ? await api.saveDestination(destination.id, body) : await api.addDestination(body);
      toast.success(X.saved);
      onSaved(saved);
      onClose();
    } catch (e) {
      sayError(e);
    } finally {
      setSaving(false);
    }
  };

  return (
    <ResponsiveOverlay state={state} size="lg" title={destination ? D.editTitle : D.addTitle}
      footer={<Button variant="primary" onPress={() => void save()} isPending={saving} data-testid="restream-destination-save">{X.save}</Button>}>
      <div className="flex flex-col gap-5" data-testid="restream-destination-form">
        {tried && (problem || !usedName) ? <Alert status="danger"><Alert.Content><Alert.Description>{problem || D.needs.name}</Alert.Description></Alert.Content></Alert> : null}
        {destination ? (
          <div className="flex items-center gap-3"><PlatformTile platform={platform} /><span className="font-medium">{p.label}</span></div>
        ) : (
          <div className="flex flex-col gap-1.5">
            <Label>{D.platform}</Label>
            <Choice value={platform} onChange={choose} aria-label={D.platform} isDetached className="grid w-full grid-cols-2 gap-2 sm:grid-cols-3">
              {PLATFORMS.map((x) => (
                <ToggleButton key={x.id} id={x.id} className="h-auto min-h-11 w-full justify-start gap-2 px-2.5 py-2"><PlatformTile platform={x.id} size={24} /> <span className="min-w-0 truncate">{x.label}</span></ToggleButton>
              ))}
            </Choice>
          </div>
        )}
        {p.account ? (
          <div className="flex flex-col gap-1.5">
            <Label>{D.how}</Label>
            <Choice value={byAccount ? "account" : "key"} onChange={(v) => { setByAccount(v === "account"); if (v === "key" && !url) setUrl(p.url); }} aria-label={D.how}>
              <ToggleButton id="account">{D.withAccount}</ToggleButton>
              <ToggleButton id="key">{D.withKey}</ToggleButton>
            </Choice>
            <p className="text-xs text-[var(--muted)]">{byAccount ? X.destinations.accountsHelp : D.keyWords}</p>
          </div>
        ) : null}
        {linked ? (
          accountsOf(platform).length ? (
            <Pick label={D.account} value={account} placeholder={D.chooseAccount} options={accountsOf(platform).map((a) => [a.id, a.name] as const)}
              onChange={(v) => { setAccount(v); if (v !== account) setCross([]); }} />
          ) : <p className="text-sm">{fmt(D.noAccount, { platform: p.label })}</p>
        ) : (
          <>
            <Field label={D.url} value={url} onChange={setUrl} mode="url" placeholder="rtmps://" help={D.urlHelp} testId="restream-url" />
            <Field label={D.key} value={key} onChange={setKey} type="password" testId="restream-key" help={destination?.hasKey ? (moved ? D.keyChanged : D.keyKeep) : D.keyHelp} />
          </>
        )}
        <Field label={D.name} value={name} onChange={setName} placeholder={usedName} testId="restream-destination-name" />
        {linked && platform === "facebook" && account && (overview.accounts.crosspost || cross.length > 0) ? <Crosspost key={account} api={api} account={account} value={cross} onChange={setCross} /> : null}
      </div>
    </ResponsiveOverlay>
  );
}
