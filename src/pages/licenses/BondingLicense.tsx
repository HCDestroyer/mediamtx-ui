import { useCallback, useState } from "react";
import { Button, Card, Chip, toast } from "@heroui/react";
import { Antenna, RefreshCw, TriangleAlert } from "lucide-react";
import type { RestreamApi } from "../../core/agent/restream";
import { ErrorView, problemOf } from "../../components/StateViews";
import { fmt, t } from "../../i18n/es";
import { errorText, useLoad } from "../radio/common";
import { KeyForm } from "./KeyForm";

const T = t.licenses;
const L = T.bonding;

const date = (unix: number | undefined) => (unix ? new Date(unix * 1000).toLocaleString("es", { day: "numeric", month: "long", year: "numeric" }) : "");

function Notice({ children }: { children: string }) {
  return (
    <p className="flex items-start gap-2 text-sm text-[var(--warning)]">
      <TriangleAlert size={16} aria-hidden className="mt-0.5 shrink-0" /> <span className="min-w-0 break-words">{children}</span>
    </p>
  );
}

/** The license to receive a signal by several connections at once. */
export function BondingLicense({ api, canEdit }: { api: RestreamApi; canEdit: boolean }) {
  const { data, error, reload } = useLoad(useCallback(() => api.license(), [api]), 15000);
  const [busy, setBusy] = useState(false);
  if (!data) return error ? <ErrorView title={T.failed} problem={problemOf(error)} onRetry={reload} /> : <Card><Card.Content className="text-sm text-[var(--muted)]">{T.loading}</Card.Content></Card>;
  const check = async () => {
    setBusy(true);
    try {
      await api.checkLicense();
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    }
    setBusy(false);
    reload();
  };
  const active = data.mode === "active";
  const most = data.plan?.streams ?? 0;
  return (
    <Card data-testid="bonding-license">
      <Card.Header className="flex flex-row flex-wrap items-center gap-3">
        <Antenna size={18} aria-hidden className="shrink-0 text-[var(--muted)]" />
        <Card.Title className="min-w-0 flex-1">{L.name}</Card.Title>
        <Chip size="sm" variant="soft" color={active ? "success" : data.hint ? "warning" : "default"} data-testid="bonding-license-mode">{active ? L.active : data.hint ? L.lapsed : L.none}</Chip>
      </Card.Header>
      <Card.Content className="flex flex-col gap-4">
        <p className="text-sm">{active ? fmt(most ? L.activeText : L.noLimitText, { n: most, used: data.used, date: date(data.until) }) : data.hint ? L.lapsedText : L.noneText}</p>
        {!data.canCheck ? <Notice>{L.noService}</Notice> : null}
        {data.code && data.message ? <Notice>{data.message}</Notice> : null}
        {data.error ? <Notice>{fmt(L.noAnswer, { error: data.error })}</Notice> : null}
        {data.hint ? <p className="text-sm text-[var(--muted)]">{fmt(L.keyHint, { hint: data.hint })}</p> : null}
        {data.hint && canEdit ? <Button variant="secondary" className="self-start" isPending={busy} onPress={() => void check()}><RefreshCw size={16} aria-hidden /> {L.check}</Button> : null}
        {data.canCheck && canEdit ? (
          <KeyForm has={Boolean(data.hint)} removeText={L.removeText} testId="bonding-license" onSave={(key) => api.setLicense(key)} onRemove={() => api.removeLicense()} onDone={reload} />
        ) : null}
      </Card.Content>
    </Card>
  );
}
