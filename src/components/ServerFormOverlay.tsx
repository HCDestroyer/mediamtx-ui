import { useState, type FormEvent } from "react";
import {
  Button,
  FieldError,
  Form,
  Input,
  Label,
  TextField,
  ToggleButton,
  type UseOverlayStateReturn,
} from "@heroui/react";
import { Choice } from "./Choice";
import { createAgentClient, AgentError, MIXED_CONTENT } from "../core/agent/api";
import { isValidApiUrl, normalizeApiUrl } from "../core/http";
import { agentTransportFor } from "../core/transport";
import { probeAll, type ProbeResult } from "../core/resolver";
import { ENDPOINT_ORDER, SERVER_COLORS, type EndpointType, type Server, type ServerDraft } from "../core/types";
import { fmt, t } from "../i18n/es";
import { EndpointProbeList } from "./EndpointProbeList";
import { ResponsiveOverlay } from "./ResponsiveOverlay";
import { FormTabs } from "./FormTabs";

const FORM_ID = "server-form";

interface Fields {
  name: string;
  color: string;
  urls: Record<EndpointType, string>;
  username: string;
  password: string;
  agentUrl: string;
  agentToken: string;
  agentUser: string;
  agentPassword: string;
  /** Kept as is: whether MediaMTX is reached through the agent. */
  viaAgent: boolean;
}

function fieldsFrom(server?: Server): Fields {
  const url = (type: EndpointType) => server?.endpoints.find((e) => e.type === type)?.apiUrl ?? "";
  return {
    name: server?.name ?? "",
    color: server?.color ?? SERVER_COLORS[0],
    urls: { lan: url("lan"), vpn: url("vpn"), public: url("public") },
    username: server?.username ?? "",
    password: server?.password ?? "",
    agentUrl: server?.agent?.url ?? "",
    agentToken: server?.agent?.token ?? "",
    agentUser: server?.agent?.username ?? "",
    agentPassword: server?.agent?.password ?? "",
    viaAgent: server?.viaAgent === true,
  };
}

function draftFrom(fields: Fields): ServerDraft {
  return {
    name: fields.name,
    color: fields.color,
    username: fields.username,
    password: fields.password,
    ...(fields.agentUrl.trim() && fields.viaAgent ? { viaAgent: true } : {}),
    ...(fields.agentUrl.trim() ? { agent: { url: fields.agentUrl, token: fields.agentToken, username: fields.agentUser, password: fields.agentPassword } } : {}),
    endpoints: ENDPOINT_ORDER.map((type) => ({ type, apiUrl: fields.urls[type] })).filter(
      (e) => e.apiUrl.trim() !== "",
    ),
  };
}

type Errors = Partial<Record<"name" | "endpoints" | "agent" | EndpointType, string>>;

function validate(fields: Fields): Errors {
  const errors: Errors = {};
  if (!fields.name.trim()) errors.name = t.servers.form.nameRequired;
  const filled = ENDPOINT_ORDER.filter((type) => fields.urls[type].trim() !== "");
  if (filled.length === 0) errors.endpoints = t.servers.form.endpointRequired;
  for (const type of filled) {
    if (!isValidApiUrl(fields.urls[type])) errors[type] = t.servers.form.endpointInvalid;
  }
  if (fields.agentUrl.trim() && !isValidApiUrl(fields.agentUrl)) errors.agent = t.servers.form.agentUrlInvalid;
  return errors;
}

interface ServerFormOverlayProps {
  state: UseOverlayStateReturn;
  /** Server being edited, or undefined to create one. */
  server?: Server;
  onSave: (draft: ServerDraft) => void;
  /** Tab to open on: "agent" when what failed is the sign-in to the agent. */
  initialTab?: "mediamtx" | "agent";
}

export function ServerFormOverlay({ state, server, onSave, initialTab }: ServerFormOverlayProps) {
  // The form is mounted only while open so every open starts from fresh fields.
  return state.isOpen ? (
    <ServerFormBody key={server?.id ?? "new"} state={state} server={server} onSave={onSave} initialTab={initialTab} />
  ) : null;
}

function ServerFormBody({ state, server, onSave, initialTab }: ServerFormOverlayProps) {
  const [fields, setFields] = useState<Fields>(() => fieldsFrom(server));
  const [errors, setErrors] = useState<Errors>({});
  const [tab, setTab] = useState<string>(initialTab ?? "mediamtx");
  const [results, setResults] = useState<ProbeResult[] | undefined>();
  const [testing, setTesting] = useState(false);
  const [agentResult, setAgentResult] = useState<{ ok: boolean; text: string } | undefined>();
  const [agentTesting, setAgentTesting] = useState(false);
  const [needsSetup, setNeedsSetup] = useState(false);

  const set = <K extends keyof Fields>(key: K, value: Fields[K]) => {
    setFields((f) => ({ ...f, [key]: value }));
    setResults(undefined);
  };

  const submit = (event: FormEvent) => {
    event.preventDefault();
    const found = validate(fields);
    setErrors(found);
    if (Object.keys(found).length > 0) {
      // Take the person to the tab with the problem when it is not on screen.
      setTab(found.agent && Object.keys(found).length === 1 ? "agent" : "mediamtx");
      return;
    }
    onSave(draftFrom(fields));
    state.close();
  };

  const test = async () => {
    const found = validate(fields);
    setErrors(found);
    if (found.endpoints || ENDPOINT_ORDER.some((type) => found[type])) {
      setTab("mediamtx");
      return;
    }
    setTab("mediamtx"); // the results show under the addresses
    setTesting(true);
    setResults(await probeAll(draftFrom(fields)));
    setTesting(false);
  };

  const agentClient = () =>
    createAgentClient({
      baseUrl: normalizeApiUrl(fields.agentUrl),
      ...(fields.agentUser.trim()
        ? { credentials: { username: fields.agentUser.trim(), password: fields.agentPassword } }
        : { token: fields.agentToken.trim() }),
      transport: agentTransportFor({ demo: server?.demo }),
    });

  const agentFailure = (error: unknown): string => {
    const status = error instanceof AgentError ? error.status : 0;
    if (status === 401) return fields.agentUser.trim() ? t.servers.form.agentAuthUser : t.servers.form.agentAuth;
    if (status === 429) return t.servers.form.agentLimited;
    if (status === MIXED_CONTENT) return t.probeFailure["mixed-content"];
    if (error instanceof AgentError && error.detail && status >= 400 && status < 500) return error.detail;
    return t.servers.form.agentFail;
  };

  const checkAgentUrl = (): boolean => {
    const found = validate(fields);
    if (!fields.agentUrl.trim() || found.agent) {
      setErrors((e) => ({ ...e, agent: found.agent ?? t.servers.form.agentUrlInvalid }));
      return false;
    }
    if (!fields.agentUser.trim() && !fields.agentToken.trim()) {
      setAgentResult({ ok: false, text: t.servers.form.agentNeedsLogin });
      return false;
    }
    return true;
  };

  const testAgent = async () => {
    if (!checkAgentUrl()) return;
    setAgentTesting(true);
    try {
      const client = agentClient();
      // An agent without accounts (older build) has no status route: fall back to the token check.
      const status = await client.authStatus().catch((error) => {
        if (error instanceof AgentError && error.status === 404) return null;
        throw error;
      });
      if (status?.setup) {
        setNeedsSetup(true);
        setAgentResult({ ok: false, text: t.servers.form.agentSetup });
        return;
      }
      if (fields.agentUser.trim()) await client.login();
      const info = await client.info();
      setNeedsSetup(false);
      setAgentResult({ ok: true, text: fmt(t.servers.form.agentOk, { version: info.version }) });
    } catch (error) {
      setAgentResult({ ok: false, text: agentFailure(error) });
    } finally {
      setAgentTesting(false);
    }
  };

  /** First run of the agent: creates the account with the API token, then it is a normal login. */
  const createAgentUser = async () => {
    const user = fields.agentUser.trim();
    if (!user || !fields.agentPassword || !fields.agentToken.trim()) {
      setAgentResult({ ok: false, text: t.servers.form.agentSetupMissing });
      return;
    }
    setAgentTesting(true);
    try {
      await createAgentClient({
        baseUrl: normalizeApiUrl(fields.agentUrl),
        token: fields.agentToken.trim(),
        transport: agentTransportFor({ demo: server?.demo }),
      }).setup(user, fields.agentPassword);
      setNeedsSetup(false);
      setAgentResult({ ok: true, text: t.servers.form.agentCreated });
    } catch (error) {
      // Here a 401 can only be the API token.
      const wrongToken = error instanceof AgentError && error.status === 401;
      setAgentResult({ ok: false, text: wrongToken ? t.servers.form.agentAuth : agentFailure(error) });
    } finally {
      setAgentTesting(false);
    }
  };

  const footer = (
    <>
      <Button variant="secondary" onPress={test} isPending={testing}>
        {t.servers.form.test}
      </Button>
      <Button variant="primary" type="submit" form={FORM_ID}>
        {t.servers.form.save}
      </Button>
    </>
  );

  return (
    <ResponsiveOverlay
      state={state}
      title={server ? t.servers.form.editTitle : t.servers.form.addTitle}
      footer={footer}
    >
      <Form id={FORM_ID} onSubmit={submit} className="flex flex-col gap-4" validationBehavior="aria">
        <FormTabs
          selected={tab} onSelect={setTab} label={server ? t.servers.form.editTitle : t.servers.form.addTitle}
          tabs={[
            { id: "mediamtx", label: t.servers.form.tabs.mediamtx, invalid: !!errors.name || !!errors.endpoints || ENDPOINT_ORDER.some((type) => errors[type]), content: (<>
              <TextField
                name="name"
                value={fields.name}
                onChange={(v) => set("name", v)}
                isInvalid={!!errors.name}
                autoFocus
              >
                <Label>{t.servers.form.name}</Label>
                <Input placeholder={t.servers.form.namePlaceholder} />
                <FieldError>{errors.name}</FieldError>
              </TextField>

              <fieldset className="flex flex-col gap-2">
                <legend className="mb-1 text-sm font-medium">{t.servers.form.color}</legend>
                <Choice aria-label={t.servers.form.color} value={fields.color} onChange={(color) => set("color", color)} isDetached className="flex w-full flex-wrap justify-start gap-2">
                  {SERVER_COLORS.map((color) => (
                    <ToggleButton
                      key={color}
                      id={color}
                      aria-label={color}
                      className="plain size-7 rounded-full outline-offset-2 data-[selected=true]:outline-solid data-[selected=true]:outline-2 data-[selected=true]:outline-[var(--foreground)]"
                      style={{ background: color }}
                    />
                  ))}
                </Choice>
              </fieldset>

              <fieldset className="flex flex-col gap-3">
                <legend className="text-sm font-medium">{t.servers.form.endpoints}</legend>
                <p className="-mt-1 text-xs text-[var(--muted)]">{t.servers.form.endpointsHelp}</p>
                {errors.endpoints ? (
                  <p role="alert" className="text-xs text-[var(--danger)]">
                    {errors.endpoints}
                  </p>
                ) : null}
                {ENDPOINT_ORDER.map((type) => (
                  <TextField
                    key={type}
                    name={`endpoint-${type}`}
                    value={fields.urls[type]}
                    onChange={(v) => set("urls", { ...fields.urls, [type]: v })}
                    isInvalid={!!errors[type]}
                  >
                    <Label>{t.network[type]}</Label>
                    <Input
                      inputMode="url"
                      autoCapitalize="none"
                      autoCorrect="off"
                      spellCheck={false}
                      placeholder={
                        type === "lan" ? "192.168.1.20:9997" : type === "vpn" ? "10.8.0.2:9997" : "https://panel.ejemplo.net"
                      }
                    />
                    <FieldError>{errors[type]}</FieldError>
                  </TextField>
                ))}
              </fieldset>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <TextField name="username" value={fields.username} onChange={(v) => set("username", v)}>
                  <Label>{t.servers.form.username}</Label>
                  <Input autoCapitalize="none" autoComplete="off" />
                </TextField>
                <TextField name="password" type="password" value={fields.password} onChange={(v) => set("password", v)}>
                  <Label>{t.servers.form.password}</Label>
                  <Input autoComplete="off" />
                </TextField>
              </div>


              {results ? (
                <div className="flex flex-col gap-2">
                  <EndpointProbeList endpoints={draftFrom(fields).endpoints} results={results} />
                  {results.find((r) => r.failure === "mixed-content") ? (
                    <p className="text-xs text-[var(--warning)]">{t.probeFailure["mixed-content"]}</p>
                  ) : null}
                  {results.find((r) => r.failure === "auth") ? (
                    <p className="text-xs text-[var(--warning)]">{t.probeFailure.auth}</p>
                  ) : null}
                </div>
              ) : null}
            </>) },
            { id: "agent", label: t.servers.form.tabs.agent, invalid: !!errors.agent, content: (<>
              <fieldset className="flex flex-col gap-3">
                <legend className="sr-only">{t.servers.form.agent}</legend>
                <p className="-mt-1 text-xs text-[var(--muted)]">{t.servers.form.agentHelp}</p>
                <TextField
                  name="agent-url"
                  value={fields.agentUrl}
                  onChange={(v) => {
                    set("agentUrl", v);
                    setAgentResult(undefined);
                  }}
                  isInvalid={!!errors.agent}
                >
                  <Label>{t.servers.form.agentUrl}</Label>
                  <Input inputMode="url" autoCapitalize="none" autoCorrect="off" spellCheck={false} placeholder="192.168.1.20:9980" />
                  <FieldError>{errors.agent}</FieldError>
                </TextField>
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <TextField name="agent-user" value={fields.agentUser} onChange={(v) => set("agentUser", v)}>
                    <Label>{t.servers.form.agentUser}</Label>
                    <Input autoCapitalize="none" autoComplete="off" />
                  </TextField>
                  <TextField name="agent-password" type="password" value={fields.agentPassword} onChange={(v) => set("agentPassword", v)}>
                    <Label>{t.servers.form.agentPassword}</Label>
                    <Input autoComplete="off" />
                  </TextField>
                </div>
                <TextField name="agent-token" type="password" value={fields.agentToken} onChange={(v) => set("agentToken", v)}>
                  <Label>{t.servers.form.agentToken}</Label>
                  <Input autoComplete="off" />
                </TextField>
                <p className="-mt-1 text-xs text-[var(--muted)]">{t.servers.form.agentTokenHelp}</p>
                <div className="flex flex-wrap items-center gap-3">
                  <Button size="sm" variant="secondary" onPress={testAgent} isPending={agentTesting} isDisabled={!fields.agentUrl.trim()}>
                    {t.servers.form.agentTest}
                  </Button>
                  {needsSetup ? (
                    <Button size="sm" variant="primary" onPress={createAgentUser} isPending={agentTesting}>
                      {t.servers.form.agentCreate}
                    </Button>
                  ) : null}
                  {agentResult ? (
                    <p role="status" className={`text-xs ${agentResult.ok ? "text-[var(--success)]" : "text-[var(--danger)]"}`}>
                      {agentResult.text}
                    </p>
                  ) : null}
                </div>
              </fieldset>
            </>) },
          ]}
        />
      </Form>
    </ResponsiveOverlay>
  );
}
