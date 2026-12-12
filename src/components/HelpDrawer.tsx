import { useMemo } from "react";
import { Button, Card, Chip, Drawer, SearchField, toast, useOverlayState } from "@heroui/react";
import { Copy } from "lucide-react";
import { ADDRESS_KINDS, ADDRESS_RULES, SERVICE_SWITCHES, type AddressKind } from "../core/addressHelp";
import { copyText } from "../core/clipboard";
import { fmt, t } from "../i18n/es";
import { useHelp } from "../store/help";

const WHERE_LABEL: Record<AddressKind["where"], string> = { input: t.help.inputs, output: t.help.outputs, both: t.help.both };

function matches(kind: AddressKind, q: string): boolean {
  if (!q) return true;
  const hay = [kind.title, kind.scheme, kind.summary, kind.format, ...kind.options.flatMap((o) => [o.name, o.text])].join(" ").toLowerCase();
  return hay.includes(q);
}

/** Reference of the address types and their options, in a drawer on the right. */
export default function HelpDrawer() {
  const open = useHelp((s) => s.open);
  const close = useHelp((s) => s.close);
  const filter = useHelp((s) => s.filter);
  const setFilter = useHelp((s) => s.setFilter);
  const query = useHelp((s) => s.query);
  const setQuery = useHelp((s) => s.setQuery);
  const state = useOverlayState({ isOpen: open, onOpenChange: (o) => (o ? undefined : close()) });
  const q = query.trim().toLowerCase();
  const kinds = useMemo(
    () => ADDRESS_KINDS.filter((k) => (filter === "all" || k.where === "both" || k.where === filter) && matches(k, q)),
    [filter, q],
  );

  return (
    <Drawer state={state}>
      <Drawer.Backdrop>
        <Drawer.Content placement="right">
          <Drawer.Dialog className="w-full max-w-xl">
            <Drawer.CloseTrigger />
            <Drawer.Header>
              <Drawer.Heading>{t.help.title}</Drawer.Heading>
              <p className="text-sm text-[var(--muted)]">{t.help.subtitle}</p>
            </Drawer.Header>
            <Drawer.Body className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <SearchField value={query} onChange={setQuery} aria-label={t.help.search} className="min-w-56 flex-1">
          <SearchField.Group>
            <SearchField.SearchIcon />
            <SearchField.Input placeholder={t.help.search} />
            <SearchField.ClearButton />
          </SearchField.Group>
        </SearchField>
        <div className="flex gap-1.5" role="group" aria-label={t.help.title}>
          {(["all", "input", "output"] as const).map((f) => (
            <Button key={f} size="sm" variant={filter === f ? "primary" : "secondary"} onPress={() => setFilter(f)} aria-pressed={filter === f}>
              {f === "all" ? t.help.all : f === "input" ? t.help.inputs : t.help.outputs}
            </Button>
          ))}
        </div>
      </div>

      <Card>
        <Card.Header>
          <Card.Title>{t.help.rulesTitle}</Card.Title>
        </Card.Header>
        <Card.Content>
          <ul className="flex list-disc flex-col gap-1.5 pl-5 text-sm">
            {ADDRESS_RULES.map((rule) => (
              <li key={rule}>{rule}</li>
            ))}
          </ul>
        </Card.Content>
      </Card>

      {kinds.length === 0 ? <p className="py-8 text-center text-sm text-[var(--muted)]">{t.help.noMatch}</p> : null}

      {kinds.map((kind) => (
        <Card key={kind.id} data-testid={`help-${kind.id}`}>
          <Card.Header className="flex flex-wrap items-center justify-start gap-2 text-left">
            <Card.Title>{kind.title}</Card.Title>
            <Chip size="sm" variant="soft" color={kind.where === "both" ? "accent" : kind.where === "input" ? "success" : "warning"}>
              {WHERE_LABEL[kind.where]}
            </Chip>
          </Card.Header>
          <Card.Content className="flex flex-col gap-3">
            <p className="text-sm">{kind.summary}</p>
            <p className="text-xs text-[var(--muted)]">
              {t.help.format}: <code className="font-mono">{kind.format}</code>
            </p>

            {kind.options.length === 0 ? (
              <p className="text-sm text-[var(--muted)]">{t.help.noOptions}</p>
            ) : (
              <div role="table" aria-label={`${kind.title}: ${t.help.option}`} className="flex flex-col gap-2">
                {kind.options.map((o) => (
                  <div key={o.name} role="row" className="flex flex-col gap-1 rounded-xl bg-[var(--surface-secondary)] px-3 py-2 text-sm">
                    <div role="cell" className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5">
                      <code className="font-mono font-semibold">#{o.name}</code>
                      <span className="text-xs text-[var(--muted)]">
                        {t.help.accepts}: {o.values}
                        {o.fallback ? ` · ${t.help.fallback}: ${o.fallback}` : ""}
                      </span>
                    </div>
                    <p role="cell" className="text-sm">{o.text}</p>
                  </div>
                ))}
              </div>
            )}

            {kind.notes?.length ? (
              <ul className="flex list-disc flex-col gap-1 pl-5 text-xs text-[var(--muted)]">
                {kind.notes.map((n) => (
                  <li key={n}>{n}</li>
                ))}
              </ul>
            ) : null}

            <div className="flex flex-col gap-1.5">
              <p className="text-xs font-medium">{t.help.examples}</p>
              {kind.examples.map((ex) => (
                <div key={ex} className="flex items-center gap-2">
                  <code className="min-w-0 flex-1 break-all rounded-lg bg-[var(--surface-secondary)] px-2 py-1 font-mono text-xs">{ex}</code>
                  <Button
                    size="sm"
                    variant="tertiary"
                    isIconOnly
                    aria-label={`${t.help.copy} ${ex}`}
                    onPress={async () => {
                      await copyText(ex);
                      toast.success(t.help.copied);
                    }}
                  >
                    <Copy size={14} aria-hidden />
                  </Button>
                </div>
              ))}
            </div>
          </Card.Content>
        </Card>
      ))}

      {!q ? (
        <Card data-testid="help-switches">
          <Card.Header>
            <Card.Title>{t.help.switchesTitle}</Card.Title>
            <Card.Description>{t.help.switchesHelp}</Card.Description>
          </Card.Header>
          <Card.Content className="flex flex-col gap-2">
            {SERVICE_SWITCHES.map((s) => (
              <div key={s.title} className="flex flex-col gap-0.5 rounded-xl bg-[var(--surface-secondary)] px-3 py-2 text-sm">
                <div className="flex flex-wrap items-baseline gap-x-3">
                  <span className="font-semibold">{s.title}</span>
                  <span className="text-xs text-[var(--muted)]">{fmt(t.help.inTab, { tab: s.where })}</span>
                </div>
                <p>{s.text}</p>
              </div>
            ))}
          </Card.Content>
        </Card>
      ) : null}
            </Drawer.Body>
          </Drawer.Dialog>
        </Drawer.Content>
      </Drawer.Backdrop>
    </Drawer>
  );
}
