import { AppearanceCard } from "../components/AppearanceCard";
import { roleHelpText, roleLabel } from "../store/account";
import { useEffect, useState, type FormEvent } from "react";
import { Button, Card, Chip, EmptyState, FieldError, Form, Input, Label, Spinner, TextField, toast, useOverlayState } from "@heroui/react";
import { KeyRound, LogOut, ShieldCheck, ShieldOff } from "lucide-react";
import { AgentError } from "../core/agent/api";
import { AgentPasswordOverlay } from "../components/AgentPasswordOverlay";
import { ResponsiveOverlay } from "../components/ResponsiveOverlay";
import { copyText } from "../core/clipboard";
import { downloadText } from "../core/download";
import { useActiveAgent } from "../hooks/useAgentClient";
import { useSignOut } from "../hooks/useSignOut";
import { fmt, t } from "../i18n/es";
import { LoadingView } from "../components/StateViews";
import { hrefFor } from "../router";
import { useAccount } from "../store/account";
import { useServers } from "../store/servers";

export default function ProfilePage() {
  const { server, agent, client } = useActiveAgent();
  const { status, user } = useAccount();
  const reload = useAccountReload();
  const updateServer = useServers((s) => s.updateServer);
  const signOut = useSignOut();
  const passwordDialog = useOverlayState();
  const setupDialog = useOverlayState();
  const disableDialog = useOverlayState();
  const recoveryDialog = useOverlayState();
  const [codes, setCodes] = useState<string[] | null>(null);

  const Frame = ({ children }: { children: React.ReactNode }) => (
    <div className="mx-auto flex w-full max-w-2xl flex-col gap-4">
      <div>
        <h1 className="page-title">{t.profile.title}</h1>
        <p className="text-sm text-[var(--muted)]">{t.profile.subtitle}</p>
      </div>
      {children}
      <AppearanceCard />
    </div>
  );

  if (!server || !agent || !client) {
    return (
      <Frame>
        <EmptyState className="py-12 text-center text-sm text-[var(--muted)]">
          {t.profile.noServer} <a href={hrefFor({ name: "servers" })} className="underline">{t.play.noAgentAction}</a>
        </EmptyState>
      </Frame>
    );
  }
  if (status === "loading" || status === "idle") {
    return <Frame><LoadingView rows={2} /></Frame>;
  }
  if (status !== "ready" || !user) {
    return (
      <Frame>
        <p className="text-sm text-[var(--muted)]">{status === "none" ? t.profile.noAccount : t.profile.loadFailed}</p>
      </Frame>
    );
  }

  const logout = async (all: boolean) => {
    try {
      await signOut?.(all);
      toast.success(all ? t.profile.loggedOutAll : t.account.loggedOut);
    } catch {
      toast.danger(t.profile.failed);
    }
  };

  return (
    <Frame>
      <Card>
        <Card.Header><Card.Title>{t.profile.account}</Card.Title></Card.Header>
        <Card.Content>
          <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-1 text-sm">
            <dt className="text-[var(--muted)]">{t.profile.user}</dt>
            <dd className="font-medium" data-testid="profile-user">{user.name}</dd>
            <dt className="text-[var(--muted)]">{t.profile.role}</dt>
            <dd>{roleLabel(user.role, user.roleName)} <span className="text-xs text-[var(--muted)]">· {roleHelpText(user)}</span></dd>
            <dt className="text-[var(--muted)]">{t.profile.lastLogin}</dt>
            <dd>{user.lastLogin ? new Date(user.lastLogin * 1000).toLocaleString("es") : t.profile.never}</dd>
          </dl>
        </Card.Content>
      </Card>

      <Card>
        <Card.Header>
          <Card.Title className="flex items-center gap-2">
            {t.profile.twoFactor}
            <Chip size="sm" variant="soft" color={user.twoFactor ? "success" : "default"} data-testid="2fa-state">
              {user.twoFactor ? t.profile.twoFactorOn : t.profile.twoFactorOff}
            </Chip>
          </Card.Title>
          <Card.Description>{t.profile.twoFactorBody}</Card.Description>
        </Card.Header>
        <Card.Content className="flex flex-wrap items-center gap-2">
          {user.twoFactor ? (
            <>
              <span className="text-sm text-[var(--muted)]">{fmt(t.profile.recoveryLeft, { n: user.recoveryLeft })}</span>
              <div className="ml-auto flex gap-2">
                <Button size="sm" variant="secondary" onPress={recoveryDialog.open}>
                  <KeyRound size={14} aria-hidden /> {t.profile.newRecovery}
                </Button>
                <Button size="sm" variant="danger-soft" onPress={disableDialog.open}>
                  <ShieldOff size={14} aria-hidden /> {t.profile.disable}
                </Button>
              </div>
            </>
          ) : (
            <Button size="sm" variant="primary" onPress={setupDialog.open}>
              <ShieldCheck size={14} aria-hidden /> {t.profile.enable}
            </Button>
          )}
        </Card.Content>
      </Card>

      <Card>
        <Card.Header><Card.Title>{t.profile.password}</Card.Title></Card.Header>
        <Card.Content>
          <Button size="sm" variant="secondary" onPress={passwordDialog.open}>{t.profile.changePassword}</Button>
        </Card.Content>
      </Card>

      <Card>
        <Card.Header>
          <Card.Title>{t.profile.sessions}</Card.Title>
          <Card.Description>{t.profile.sessionsBody}</Card.Description>
        </Card.Header>
        <Card.Content className="flex flex-wrap gap-2">
          <Button size="sm" variant="secondary" onPress={() => void logout(false)}>
            <LogOut size={14} aria-hidden /> {t.profile.logout}
          </Button>
          <Button size="sm" variant="ghost" onPress={() => void logout(true)}>{t.profile.logoutAll}</Button>
        </Card.Content>
      </Card>

      <AgentPasswordOverlay
        state={passwordDialog}
        username={user.name}
        onChange={async (current, next) => {
          await client.changePassword(current, next);
          const { id: _id, ...draft } = server;
          updateServer(server.id, { ...draft, ...(draft.viaAgent ? { password: next } : {}), agent: { ...agent, password: next } });
          toast.success(t.agentAccount.changed);
        }}
      />
      {setupDialog.isOpen ? (
        <SetupTwoFactor
          state={setupDialog}
          start={() => client.twoFactorSetup()}
          confirm={async (code) => {
            const list = await client.twoFactorEnable(code);
            toast.success(t.profile.enabled);
            reload();
            setCodes(list);
          }}
        />
      ) : null}
      {disableDialog.isOpen ? (
        <PasswordAndCode state={disableDialog} title={t.profile.disableTitle} body={t.profile.disableBody} action={t.profile.disable}
          onSubmit={async (password, code) => {
            await client.twoFactorDisable(password, code);
            toast.success(t.profile.twoFactorOff);
            reload();
          }} />
      ) : null}
      {recoveryDialog.isOpen ? (
        <PasswordAndCode state={recoveryDialog} title={t.profile.newRecovery} body={t.profile.recoveryAsk} action={t.profile.newRecovery}
          onSubmit={async (password, code) => {
            setCodes(await client.twoFactorRecovery(password, code));
            reload();
          }} />
      ) : null}
      <RecoveryCodes codes={codes} onClose={() => setCodes(null)} />
    </Frame>
  );
}

/** Re-reads the account after a change (2FA on or off, codes used up). */
function useAccountReload(): () => void {
  const { client } = useActiveAgent();
  return () => {
    if (!client) return;
    void client.me().then((user) => useAccount.getState().set({ user, status: "ready" })).catch(() => undefined);
  };
}

function errorMessage(error: unknown): string {
  if (error instanceof AgentError && error.status === 401) return t.profile.wrongCode;
  if (error instanceof AgentError && error.detail) return error.detail;
  return t.profile.failed;
}

function SetupTwoFactor({ state, start, confirm }: {
  state: ReturnType<typeof useOverlayState>;
  start: () => Promise<{ secret: string; uri: string }>;
  confirm: (code: string) => Promise<void>;
}) {
  const [info, setInfo] = useState<{ secret: string; uri: string } | null>(null);
  const [qr, setQr] = useState("");
  const [code, setCode] = useState("");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);

  useEffect(() => {
    let alive = true;
    void (async () => {
      try {
        const data = await start();
        if (!alive) return;
        setInfo(data);
        const QRCode = await import("qrcode");
        const svg = await QRCode.toString(data.uri, { type: "svg", margin: 1, width: 192 });
        if (alive) setQr(svg);
      } catch (e) {
        if (alive) setError(errorMessage(e));
      }
    })();
    return () => {
      alive = false;
    };
  }, []); // eslint-disable-line react-hooks/exhaustive-deps -- one secret per opening

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setPending(true);
    setError("");
    try {
      await confirm(code.trim());
      state.close();
    } catch (e) {
      setError(errorMessage(e));
      setPending(false);
    }
  };

  return (
    <ResponsiveOverlay
      state={state}
      title={t.profile.setupTitle}
      footer={<Button variant="primary" type="submit" form="2fa-setup" isPending={pending} isDisabled={!info || code.trim().length < 6}>{t.profile.confirm}</Button>}
    >
      <Form id="2fa-setup" onSubmit={submit} className="flex flex-col gap-4" validationBehavior="aria">
        <p className="text-sm">{t.profile.setupStep1}</p>
        {qr ? <div className="mx-auto rounded-lg bg-white p-2" role="img" aria-label="QR" data-testid="2fa-qr" dangerouslySetInnerHTML={{ __html: qr }} /> : <div className="grid h-48 place-items-center"><Spinner /></div>}
        {info ? (
          <p className="text-xs text-[var(--muted)]">
            {t.profile.setupManual} <code className="select-all break-all font-mono text-[var(--foreground)]" data-testid="2fa-secret">{info.secret}</code>
          </p>
        ) : null}
        <p className="text-sm">{t.profile.setupStep2}</p>
        <TextField value={code} onChange={setCode} isInvalid={!!error}>
          <Label>{t.twoFactor.code}</Label>
          <Input inputMode="numeric" autoComplete="one-time-code" placeholder="123456" className="tracking-widest" />
          <FieldError>{error}</FieldError>
        </TextField>
      </Form>
    </ResponsiveOverlay>
  );
}

function PasswordAndCode({ state, title, body, action, onSubmit }: {
  state: ReturnType<typeof useOverlayState>; title: string; body: string; action: string;
  onSubmit: (password: string, code: string) => Promise<void>;
}) {
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setPending(true);
    setError("");
    try {
      await onSubmit(password, code.trim());
      state.close();
    } catch (e) {
      setError(e instanceof AgentError && e.status === 401 ? t.profile.wrongCode : errorMessage(e));
      setPending(false);
    }
  };
  return (
    <ResponsiveOverlay
      state={state}
      title={title}
      footer={<Button variant="primary" type="submit" form="2fa-pw" isPending={pending} isDisabled={!password || !code.trim()}>{action}</Button>}
    >
      <Form id="2fa-pw" onSubmit={submit} className="flex flex-col gap-4" validationBehavior="aria">
        <p className="text-sm text-[var(--muted)]">{body}</p>
        <TextField type="password" value={password} onChange={setPassword} autoFocus>
          <Label>{t.profile.currentPassword}</Label>
          <Input autoComplete="current-password" />
        </TextField>
        <TextField value={code} onChange={setCode} isInvalid={!!error}>
          <Label>{t.twoFactor.code}</Label>
          <Input inputMode="numeric" autoComplete="one-time-code" className="tracking-widest" />
          <FieldError>{error}</FieldError>
        </TextField>
      </Form>
    </ResponsiveOverlay>
  );
}

function RecoveryCodes({ codes, onClose }: { codes: string[] | null; onClose: () => void }) {
  const state = useOverlayState({ isOpen: codes !== null, onOpenChange: (o) => !o && onClose() });
  if (!codes) return null;
  const text = codes.join("\n");
  return (
    <ResponsiveOverlay
      state={state}
      title={t.profile.recoveryTitle}
      cancel={false}
      footer={<Button variant="primary" onPress={onClose}>{t.profile.done}</Button>}
    >
      <div className="flex flex-col gap-3">
        <p className="text-sm text-[var(--muted)]">{t.profile.recoveryBody}</p>
        <ul className="grid grid-cols-2 gap-1 rounded-lg bg-[var(--surface-secondary)] p-3 font-mono text-sm" data-testid="recovery-codes">
          {codes.map((c) => <li key={c}>{c}</li>)}
        </ul>
        <div className="flex gap-2">
          <Button size="sm" variant="secondary" onPress={async () => { if (await copyText(text)) toast.success(t.profile.copied); }}>{t.profile.copyAll}</Button>
          <Button size="sm" variant="secondary" onPress={() => downloadText("nodo-recovery-codes.txt", text + "\n")}>{t.profile.download}</Button>
        </div>
      </div>
    </ResponsiveOverlay>
  );
}
