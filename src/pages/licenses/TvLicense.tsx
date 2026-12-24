import { useCallback } from "react";
import { Card, Chip } from "@heroui/react";
import { ArrowRight, Tv } from "lucide-react";
import type { iptvApi } from "../../core/agent/iptv";
import { fmt, t } from "../../i18n/es";
import { hrefFor } from "../../router";
import { errorText, useLoad } from "../radio/common";
import { KeyForm, type AlsoIn } from "./KeyForm";

const T = t.licenses;

/** Nodo TV's license: whether there is one, and which servers of the catalog it opens. */
export function TvLicense({ api, has, canEdit, also, onSave, onDone }: {
  api: ReturnType<typeof iptvApi>; has: boolean; canEdit: boolean; also?: AlsoIn; onSave: (key: string) => Promise<unknown>; onDone: () => void;
}) {
  const catalog = useLoad(useCallback(() => (has ? api.relayCatalog() : Promise.resolve(null)), [api, has]));
  const n = catalog.data?.servers.length ?? 0;
  const problem = catalog.error ? errorText(catalog.error) : catalog.data?.error;
  const text = !has ? T.tv.noneText : problem ? fmt(T.tv.noAnswer, { error: problem }) : !catalog.data ? T.tv.checking
    : n === 0 ? T.tv.catalogNone : n === 1 ? T.tv.catalogOne : fmt(T.tv.catalog, { n });
  return (
    <Card data-testid="tv-license">
      <Card.Header className="flex flex-row flex-wrap items-center gap-3">
        <Tv size={18} aria-hidden className="shrink-0 text-[var(--muted)]" />
        <Card.Title className="min-w-0 flex-1">{T.tv.name}</Card.Title>
        <Chip size="sm" variant="soft" color={has ? (problem ? "warning" : "success") : "default"} data-testid="tv-license-mode">{has ? T.tv.set : T.tv.none}</Chip>
      </Card.Header>
      <Card.Content className="flex flex-col gap-4">
        <p className={`break-words text-sm ${has && problem ? "text-[var(--warning)]" : ""}`}>{text}</p>
        {has ? (
          <a href={hrefFor({ name: "iptv", tab: "settings" })} className="inline-flex items-center gap-1 self-start text-sm font-semibold underline">{T.tv.choose} <ArrowRight size={14} aria-hidden /></a>
        ) : null}
        {canEdit ? <KeyForm has={has} also={also} removeText={T.tv.removeText} testId="tv-license" onSave={onSave} onRemove={() => onSave("-")}
          onDone={() => { catalog.reload(); onDone(); }} /> : null}
      </Card.Content>
    </Card>
  );
}
