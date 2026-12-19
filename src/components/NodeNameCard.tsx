import { useEffect, useState } from "react";
import { Button, Card, Input, Label, TextField, toast } from "@heroui/react";
import { AgentError, type AgentClient } from "../core/agent/api";
import { t } from "../i18n/es";
import { useAgentInfo } from "../store/agentInfo";

const MAX = 60;

/**
 * The node's own name ("Hotel Centro"). It lives on the agent, so every panel that opens this Nodo shows it in the
 * server selector and the browser tab. Admins change it; the others see it.
 */
export function NodeNameCard({ client, canEdit }: { client: AgentClient; canEdit: boolean }) {
  const saved = useAgentInfo((s) => s.name) ?? "";
  const setInfo = useAgentInfo((s) => s.set);
  const [name, setName] = useState(saved);
  const [busy, setBusy] = useState(false);
  useEffect(() => setName(saved), [saved]);
  const clean = name.trim().replace(/\s+/g, " ");
  const dirty = clean !== saved;

  const save = async () => {
    setBusy(true);
    try {
      const r = await client.setNodeName(clean);
      setInfo({ name: r.name || null });
      setName(r.name);
      toast.success(r.name ? t.nodeName.saved : t.nodeName.cleared);
    } catch (e) {
      toast.danger((e instanceof AgentError && e.detail) || t.nodeName.failed);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card>
      <Card.Header>
        <Card.Title>{t.nodeName.title}</Card.Title>
        <Card.Description>{t.nodeName.help}</Card.Description>
      </Card.Header>
      <Card.Content>
        <form className="flex flex-col gap-3 sm:flex-row sm:items-end" onSubmit={(e) => { e.preventDefault(); if (dirty) void save(); }}>
          <TextField value={name} onChange={setName} isDisabled={!canEdit || busy} className="min-w-0 flex-1">
            <Label>{t.nodeName.label}</Label>
            <Input placeholder={t.nodeName.placeholder} maxLength={MAX} data-testid="node-name" />
          </TextField>
          {canEdit ? <Button type="submit" isDisabled={!dirty || busy} className="sm:self-end">{t.nodeName.save}</Button> : null}
        </form>
        {!canEdit ? <p className="mt-2 text-xs text-[var(--muted)]">{t.nodeName.readOnly}</p> : null}
      </Card.Content>
    </Card>
  );
}
