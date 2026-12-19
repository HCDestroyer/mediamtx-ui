import { requestTwoFactorCode } from "../store/twoFactor";
import { useState, type FormEvent } from "react";
import { Button, FieldError, Form, Input, Label, TextField, toast, type UseOverlayStateReturn } from "@heroui/react";
import { buildAgentServer, checkAgent, hostLabel, loopbackMismatch, type ConnectFailure } from "../core/agent/connect";
import { isNative } from "../core/native";
import { isValidApiUrl } from "../core/http";
import { fmt, t } from "../i18n/es";
import { useServers } from "../store/servers";
import { ResponsiveOverlay } from "./ResponsiveOverlay";

const FORM_ID = "connect-agent-form";

interface Props {
  state: UseOverlayStateReturn;
  /** Address to start from, normally the origin that served the panel. */
  initialUrl?: string;
}

export function ConnectAgentOverlay(props: Props) {
  // Mounted only while open so every open starts clean.
  return props.state.isOpen ? <Body {...props} /> : null;
}

function Body({ state, initialUrl = "" }: Props) {
  const [url, setUrl] = useState(initialUrl);
  const [name, setName] = useState("");
  const [username, setUsername] = useState("admin");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [urlError, setUrlError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);

  const failure = (reason: ConnectFailure): string => (t.connect.failures as Record<string, string>)[reason] ?? t.connect.failures.unreachable;

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setError(null);
    if (!isValidApiUrl(url)) return setUrlError(t.connect.urlInvalid);
    setUrlError(null);
    if (!username.trim() || !password) return setError(t.connect.credentialsRequired);
    setPending(true);
    const result = await checkAgent({ name, url, username, password }, undefined, undefined, requestTwoFactorCode);
    setPending(false);
    if (!result.ok) return setError(failure(result.reason));

    const server = useServers.getState().addServer(buildAgentServer({ name, url, username, password }));
    useServers.getState().setActiveServer(server.id);
    state.close();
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
    <ResponsiveOverlay
      state={state}
      title={t.connect.title}
      footer={
        <Button variant="primary" type="submit" form={FORM_ID} isPending={pending}>
          {pending ? t.connect.connecting : t.connect.connect}
        </Button>
      }
    >
      <Form id={FORM_ID} onSubmit={submit} className="flex flex-col gap-4" validationBehavior="aria">
        <p className="text-sm text-[var(--muted)]">{t.connect.body}</p>
        <TextField value={url} onChange={(v) => { setUrl(v); setUrlError(null); }} isInvalid={!!urlError} autoFocus={!initialUrl}>
          <Label>{t.connect.url}</Label>
          <Input inputMode="url" autoCapitalize="none" autoCorrect="off" spellCheck={false} placeholder="192.168.1.20:9980" />
          <FieldError>{urlError}</FieldError>
        </TextField>
        <p className="-mt-2 text-xs text-[var(--muted)]">{t.connect.urlHelp}</p>
        {loopbackMismatch(url, window.location.hostname, isNative()) ? (
          <p role="status" className="-mt-2 text-sm text-[var(--warning)]">
            {t.connect.loopbackWarning}
          </p>
        ) : null}
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <TextField value={username} onChange={setUsername} autoComplete="username">
            <Label>{t.connect.username}</Label>
            <Input autoCapitalize="none" autoCorrect="off" spellCheck={false} />
          </TextField>
          <TextField type="password" value={password} onChange={setPassword} autoComplete="current-password" autoFocus={Boolean(initialUrl)}>
            <Label>{t.connect.password}</Label>
            <Input />
          </TextField>
        </div>
        <TextField value={name} onChange={setName}>
          <Label>{t.connect.name}</Label>
          <Input placeholder={hostLabel(url) || t.connect.namePlaceholder} />
        </TextField>
        {error ? (
          <p role="alert" className="text-sm text-[var(--danger)]">
            {error}
          </p>
        ) : null}
      </Form>
    </ResponsiveOverlay>
  );
}
