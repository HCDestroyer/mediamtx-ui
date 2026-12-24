import { useState, type FormEvent } from "react";
import { Alert, Button, Card, FieldError, Form, Input, Label, TextField, toast } from "@heroui/react";
import { ProductMark } from "./ProductBrand";
import { buildAgentServer, checkAgent, type ConnectFailure, type EmbeddedAgent } from "../core/agent/connect";
import { PRODUCT_NAME } from "../core/product";
import { fmt, t } from "../i18n/es";
import { useProduct } from "../store/agentInfo";
import { useServers } from "../store/servers";
import { requestTwoFactorCode } from "../store/twoFactor";

interface Props {
  agent: EmbeddedAgent;
  /** The person wants a different server instead of this one. */
  onOther: () => void;
}

/**
 * What a panel served by an agent shows first: the agent's own sign-in, nothing else. There is no list of servers
 * to lose and no second account to create; a panel opened from the agent just enters the agent.
 */
export function EmbeddedEntry({ agent, onOther }: Props) {
  const product = PRODUCT_NAME[useProduct()];
  const [username, setUsername] = useState("admin");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);

  const failure = (reason: ConnectFailure): string => (t.connect.failures as Record<string, string>)[reason] ?? t.connect.failures.unreachable;

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setError(null);
    if (!username.trim() || !password) return setError(t.connect.credentialsRequired);
    setPending(true);
    const draft = { name: t.entry.serverName, url: agent.url, username, password };
    const result = await checkAgent(draft, undefined, undefined, requestTwoFactorCode);
    setPending(false);
    if (!result.ok) return setError(failure(result.reason));
    const server = useServers.getState().addServer(buildAgentServer(draft));
    useServers.getState().setActiveServer(server.id);
    if (result.mediamtx.state === "up") {
      toast.success(fmt(t.connect.connected, { name: server.name }), { description: fmt(t.connect.versions, { agent: result.agentVersion, mediamtx: result.mediamtx.version }) });
    } else if (result.mediamtx.state === "none") {
      toast.success(fmt(t.connect.connected, { name: server.name }));
    } else {
      toast.warning(fmt(t.connect.connectedNoMediamtx, { name: server.name }), { description: t.connect.mediamtxHint });
    }
    window.location.hash = "#/";
  };

  return (
    <main className="grid min-h-dvh grid-cols-[minmax(0,1fr)] place-items-center bg-[var(--background)] px-4 py-8 pt-safe pb-safe">
      <Card className="w-full max-w-md">
        <Card.Content className="flex flex-col gap-5 p-1 sm:p-3">
          <div className="flex flex-col gap-2">
            <ProductMark size={44} />
            <h1 className="text-2xl font-bold tracking-tight">{agent.needsFirstUser ? t.entry.noAccountTitle : fmt(t.entry.title, { product })}</h1>
            <p className="text-sm text-[var(--muted)]">{agent.needsFirstUser ? t.entry.noAccountBody : fmt(t.entry.body, { product })}</p>
          </div>

          {!agent.needsFirstUser ? (
            <Form onSubmit={submit} className="flex flex-col gap-4" validationBehavior="aria">
              <TextField value={username} onChange={setUsername} autoComplete="username">
                <Label>{t.connect.username}</Label>
                <Input autoCapitalize="none" autoCorrect="off" spellCheck={false} />
              </TextField>
              <TextField type="password" value={password} onChange={setPassword} autoComplete="current-password" autoFocus isInvalid={!!error}>
                <Label>{t.connect.password}</Label>
                <Input />
                <FieldError>{error}</FieldError>
              </TextField>
              <Button variant="primary" type="submit" isPending={pending} fullWidth>
                {pending ? t.connect.connecting : t.entry.submit}
              </Button>
            </Form>
          ) : (
            <>
              <pre className="whitespace-pre-wrap break-all rounded-lg border border-[var(--border)] bg-[var(--surface-secondary)] p-3 font-mono text-sm"><code>{t.entry.noAccountCommand}</code></pre>
              <Alert status="accent">
                <Alert.Indicator />
                <Alert.Content>
                  <Alert.Description>{agent.url}</Alert.Description>
                </Alert.Content>
              </Alert>
              <Button variant="primary" onPress={() => window.location.reload()} fullWidth>
                {t.entry.reload}
              </Button>
            </>
          )}
          <Button variant="ghost" onPress={onOther} fullWidth>
            {t.entry.other}
          </Button>
        </Card.Content>
      </Card>
    </main>
  );
}
