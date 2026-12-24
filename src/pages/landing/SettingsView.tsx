import { useCallback, useState } from "react";
import { Button, Card, Chip, toast } from "@heroui/react";
import { Send, X } from "lucide-react";
import { same, type LandingApi } from "../../core/agent/landing";
import type { LandingSettings } from "../../core/landing/types";
import { ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { SwitchField, WhyDisabled } from "../../components/SwitchField";
import { T, Text, errorText, useLeaveGuard, useLoad } from "./common";
import { SaveBar } from "./ContentView";
import { MediaLibrary } from "./MediaLibrary";

const S = T.settings;

/** What goes to the server: the token only when one was typed, never the «configured» flag. */
function outgoing(s: LandingSettings, token: string, clear: boolean): LandingSettings {
  return {
    enabled: s.enabled,
    payments: s.payments,
    notify: { telegramChat: s.notify.telegramChat.trim(), webhook: s.notify.webhook.trim(), telegramToken: token.trim(), ...(clear ? { clearTelegram: true } : {}) },
  };
}

/** The site on or off, how customers pay, where the notices go, and the images. */
export function SettingsView({ api }: { api: LandingApi }) {
  const { data, error, reload } = useLoad(useCallback(() => api.settings(), [api]));
  const content = useLoad(useCallback(() => api.content(), [api]));
  const [saved, setSaved] = useState<LandingSettings | null>(null);
  const [draft, setDraft] = useState<LandingSettings | null>(null);
  const [token, setToken] = useState("");
  const [clear, setClear] = useState(false);
  const [busy, setBusy] = useState(false);
  const [testing, setTesting] = useState(false);
  const base = saved ?? data;
  const v = draft ?? base;
  const dirty = Boolean((draft && base && !same(draft, base)) || token.trim() || clear);
  useLeaveGuard(dirty);
  if (error && !data) return <ErrorView title={T.failed} problem={problemOf(error)} onRetry={reload} />;
  if (!v) return <LoadingView label={T.loading} rows={4} />;

  const pay = v.payments;
  const setPay = (p: Partial<LandingSettings["payments"]>) => setDraft({ ...v, payments: { ...pay, ...p } });
  const setNotify = (n: Partial<LandingSettings["notify"]>) => setDraft({ ...v, notify: { ...v.notify, ...n } });
  const noMethod = !pay.transfer.enabled && !pay.link.enabled && !pay.contact.enabled;
  const save = async () => {
    setBusy(true);
    try {
      const next = await api.saveSettings(outgoing(v, token, clear));
      setSaved(next ?? { ...v, notify: { ...v.notify, telegramSet: clear ? false : Boolean(token.trim()) || v.notify.telegramSet } });
      setDraft(null);
      setToken("");
      setClear(false);
      toast.success(T.saved);
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  const test = async () => {
    setTesting(true);
    try {
      await api.testNotify();
      toast.success(S.testSent);
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    } finally {
      setTesting(false);
    }
  };

  return (
    <section className="flex min-w-0 max-w-3xl flex-col gap-4">
      <SaveBar dirty={dirty} busy={busy} canSave onSave={() => void save()} onDiscard={() => { setDraft(null); setToken(""); setClear(false); }} />

      <Card>
        <Card.Header><Card.Title>{S.site}</Card.Title></Card.Header>
        <Card.Content>
          <SwitchField label={S.enabled} help={S.enabledHelp} isSelected={v.enabled} onChange={(enabled) => setDraft({ ...v, enabled })} />
        </Card.Content>
      </Card>

      <Card>
        <Card.Header><Card.Title>{S.payments}</Card.Title><Card.Description>{S.paymentsHelp}</Card.Description></Card.Header>
        <Card.Content className="flex min-w-0 flex-col gap-5">
          <div className="flex min-w-0 flex-col gap-3">
            <SwitchField label={S.transfer} help={S.transferHelp} isSelected={pay.transfer.enabled} onChange={(enabled) => setPay({ transfer: { ...pay.transfer, enabled } })} />
            {pay.transfer.enabled ? (
              <Text label={S.transferDetails} value={pay.transfer.details} onChange={(details) => setPay({ transfer: { ...pay.transfer, details } })} rows={4}
                placeholder={S.transferPlaceholder} testId="landing-transfer-details" />
            ) : null}
          </div>
          <div className="flex min-w-0 flex-col gap-3 border-t border-[var(--border)] pt-4">
            <SwitchField label={S.link} help={S.linkHelp} isSelected={pay.link.enabled} onChange={(enabled) => setPay({ link: { ...pay.link, enabled } })} />
            {pay.link.enabled ? (
              <div className="grid min-w-0 gap-4 md:grid-cols-2">
                <Text label={S.linkLabel} value={pay.link.label} onChange={(label) => setPay({ link: { ...pay.link, label } })} />
                <Text label={S.linkUrl} value={pay.link.url} onChange={(url) => setPay({ link: { ...pay.link, url: url.trim() } })} help={S.linkUrlHelp} mode="url" placeholder="https://" />
              </div>
            ) : null}
          </div>
          <div className="flex min-w-0 flex-col gap-3 border-t border-[var(--border)] pt-4">
            <SwitchField label={S.contact} help={S.contactHelp} isSelected={pay.contact.enabled} onChange={(enabled) => setPay({ contact: { ...pay.contact, enabled } })} />
            {pay.contact.enabled ? (
              <Text label={S.contactLabel} value={pay.contact.label} onChange={(label) => setPay({ contact: { ...pay.contact, label } })} />
            ) : null}
          </div>
          {noMethod ? <WhyDisabled reason={S.noMethod} /> : null}
        </Card.Content>
      </Card>

      <Card>
        <Card.Header><Card.Title>{S.notify}</Card.Title><Card.Description>{S.notifyHelp}</Card.Description></Card.Header>
        <Card.Content className="flex min-w-0 flex-col gap-4">
          <div className="flex min-w-0 flex-col gap-2">
            {v.notify.telegramSet && !clear ? (
              <div className="flex flex-wrap items-center gap-2">
                <Chip size="sm" variant="soft" color="success">{S.telegramSet}</Chip>
                <Button size="sm" variant="ghost" onPress={() => { setClear(true); setToken(""); }} data-testid="landing-telegram-clear"><X size={14} aria-hidden /> {S.telegramClear}</Button>
              </div>
            ) : null}
            {clear ? <p className="text-xs text-[var(--warning)]">{S.telegramCleared}</p> : null}
            <Text label={S.telegramToken} value={token} onChange={(t) => { setToken(t); if (t) setClear(false); }} type="password" mode="url"
              placeholder={v.notify.telegramSet && !clear ? S.telegramReplace : "123456:ABC…"} help={S.telegramTokenHelp} testId="landing-telegram-token" />
          </div>
          <Text label={S.telegramChat} value={v.notify.telegramChat} onChange={(telegramChat) => setNotify({ telegramChat })} help={S.telegramChatHelp} mode="url" />
          <Text label={S.webhook} value={v.notify.webhook} onChange={(webhook) => setNotify({ webhook })} help={S.webhookHelp} mode="url" placeholder="https://" />
          <div className="flex flex-col gap-1">
            <div><Button variant="secondary" isPending={testing} isDisabled={dirty} onPress={() => void test()} data-testid="landing-notify-test"><Send size={15} aria-hidden /> {S.test}</Button></div>
            {dirty ? <WhyDisabled reason={S.testDirty} /> : null}
          </div>
        </Card.Content>
      </Card>

      <MediaLibrary api={api} logo={content.data?.brand.logo} onChanged={content.reload} />
    </section>
  );
}
