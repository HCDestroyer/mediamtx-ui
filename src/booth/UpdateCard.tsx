import { Button, Card, Chip, ProgressBar, toast } from "@heroui/react";
import { Download, FolderOpen, RefreshCw } from "lucide-react";
import { api, type UpdateView } from "./api";
import { B, errorText, fmt, num } from "./common";

const U = B.update;

function megas(bytes: number): string {
  return num(bytes / (1 << 20), 1);
}

/** The program's version and the new one the station's server offers. Nothing installs by itself. */
export function UpdateCard({ update, reload }: { update: UpdateView; reload: () => void }) {
  const run = async (action: "check" | "download" | "show") => {
    try {
      const v = await api.updateAction(action);
      if (action === "check") {
        if (v.error) toast.danger(U.failed, { description: errorText(new Error(v.error)) });
        else if (!v.latest) toast.success(U.upToDate);
      }
    } catch (e) {
      toast.danger(B.failed, { description: errorText(e) });
    }
    reload();
  };
  const { latest, size = 0, got = 0, file, downloading } = update;
  return (
    <Card data-testid="booth-update">
      <Card.Header>
        <Card.Title className="flex flex-wrap items-center gap-2">
          {U.title}
          {latest ? <Chip size="sm" variant="soft" color="accent">{fmt(U.available, { version: latest })}</Chip> : null}
        </Card.Title>
        <Card.Description>{fmt(U.current, { version: update.version })}</Card.Description>
      </Card.Header>
      <Card.Content className="flex flex-col gap-3">
        {!latest ? <p className="text-sm text-[var(--muted)]">{U.help}</p> : null}
        {latest && !update.canDownload ? <p className="text-sm">{U.cloud}</p> : null}
        {latest && update.canDownload && !file ? <p className="text-sm">{U.offer}</p> : null}
        {file ? (
          <>
            <p className="text-sm">{U.ready}</p>
            <p className="break-all text-xs text-[var(--muted)]">{file}</p>
          </>
        ) : null}
        {downloading ? (
          <ProgressBar aria-label={U.downloading} value={size ? Math.min(100, (got * 100) / size) : 0} className="max-w-sm">
            <span className="text-xs text-[var(--muted)]">{fmt(U.progress, { got: megas(got), size: megas(size) })}</span>
            <ProgressBar.Track><ProgressBar.Fill /></ProgressBar.Track>
          </ProgressBar>
        ) : null}
        {update.error ? <p role="alert" className="break-words text-sm text-[var(--danger)]">{errorText(new Error(update.error))}</p> : null}
        <div className="flex flex-wrap gap-2">
          {file ? (
            <Button variant="primary" onPress={() => void run("show")} data-testid="booth-update-show"><FolderOpen size={14} aria-hidden />{U.show}</Button>
          ) : latest && update.canDownload ? (
            <Button variant="primary" isPending={downloading} onPress={() => void run("download")} data-testid="booth-update-download">
              <Download size={14} aria-hidden />{fmt(U.download, { size: megas(size) })}
            </Button>
          ) : null}
          <Button variant="secondary" isDisabled={downloading} onPress={() => void run("check")} data-testid="booth-update-check"><RefreshCw size={14} aria-hidden />{U.check}</Button>
        </div>
      </Card.Content>
    </Card>
  );
}
