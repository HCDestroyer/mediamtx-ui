import { useCallback, useEffect, useState, type FormEvent } from "react";
import { AlertDialog, Alert, Button, Chip, EmptyState, FieldError, Form, Input, Label, ListBox, Select, Spinner, TextField, toast, useOverlayState } from "@heroui/react";
import { KeyRound, ShieldOff, Trash2, UserPlus, Users } from "lucide-react";
import { AgentError } from "../core/agent/api";
import type { AgentRole, AgentUser } from "../core/agent/types";
import { ResponsiveOverlay } from "../components/ResponsiveOverlay";
import { useActiveAgent } from "../hooks/useAgentClient";
import { fmt, t } from "../i18n/es";
import { hrefFor } from "../router";
import { useAccount } from "../store/account";

const ROLES: AgentRole[] = ["admin", "operator", "viewer"];
const MIN_PASSWORD = 8;

function errorText(error: unknown): string {
  if (error instanceof AgentError) {
    if (error.status === 409 && /administrator/i.test(error.detail ?? "")) return t.users.lastAdmin;
    if (error.status === 409) return t.users.exists;
    if (error.detail) return error.detail;
  }
  return t.users.failed;
}

function RoleSelect({ value, onChange, label }: { value: AgentRole; onChange: (r: AgentRole) => void; label: string }) {
  return (
    <Select selectedKey={value} onSelectionChange={(k) => onChange(String(k) as AgentRole)} aria-label={label} className="w-44">
      <Select.Trigger>
        <Select.Value />
        <Select.Indicator />
      </Select.Trigger>
      <Select.Popover>
        <ListBox>
          {ROLES.map((r) => (
            <ListBox.Item key={r} id={r} textValue={t.account.roles[r]}>
              <span className="flex flex-col">
                <span>{t.account.roles[r]}</span>
                <span className="text-xs text-[var(--muted)]">{t.account.roleHelp[r]}</span>
              </span>
            </ListBox.Item>
          ))}
        </ListBox>
      </Select.Popover>
    </Select>
  );
}

export default function UsersPage() {
  const { client } = useActiveAgent();
  const me = useAccount((s) => s.user);
  const [users, setUsers] = useState<AgentUser[] | null>(null);
  const [problem, setProblem] = useState<"forbidden" | "error" | null>(null);
  const [target, setTarget] = useState<AgentUser | null>(null);
  const addDialog = useOverlayState();
  const passwordDialog = useOverlayState();
  const removeDialog = useOverlayState();
  const resetDialog = useOverlayState();

  const load = useCallback(async () => {
    if (!client) return;
    try {
      setUsers(await client.users());
      setProblem(null);
    } catch (error) {
      setProblem(error instanceof AgentError && (error.status === 403 || error.status === 404) ? "forbidden" : "error");
    }
  }, [client]);

  useEffect(() => {
    void load();
  }, [load]);

  const act = async (work: () => Promise<unknown>, ok: string) => {
    try {
      await work();
      toast.success(ok);
      await load();
    } catch (error) {
      toast.danger(t.users.failed, { description: errorText(error) });
    }
  };

  return (
    <div className="flex max-w-4xl flex-col gap-4">
      <div className="flex flex-wrap items-start gap-3">
        <div className="min-w-[14rem] flex-1">
          <h1 className="text-2xl font-bold tracking-tight">{t.users.title}</h1>
          <p className="text-sm text-[var(--muted)]">{t.users.subtitle}</p>
        </div>
        <Button variant="primary" onPress={addDialog.open} isDisabled={!users}>
          <UserPlus size={16} aria-hidden /> {t.users.add}
        </Button>
      </div>

      {!client ? (
        <EmptyState className="py-16 text-center text-sm text-[var(--muted)]">
          {t.users.noServer} <a href={hrefFor({ name: "servers" })} className="underline">{t.play.noAgentAction}</a>
        </EmptyState>
      ) : problem ? (
        <Alert status="warning">
          <Alert.Content>
            <Alert.Description>{problem === "forbidden" ? t.users.forbidden : t.users.loadFailed}</Alert.Description>
          </Alert.Content>
        </Alert>
      ) : !users ? (
        <div className="grid place-items-center py-16"><Spinner /></div>
      ) : (
        <ul className="divide-y divide-[var(--border)] rounded-lg border border-[var(--border)]" data-testid="user-list">
          {users.map((u) => {
            const self = u.name === me?.name;
            return (
              <li key={u.name} className="flex flex-wrap items-center gap-3 px-3 py-2.5" data-testid={`user-${u.name}`}>
                <Users size={16} aria-hidden className="text-[var(--muted)]" />
                <div className="min-w-0 flex-1">
                  <p className="truncate font-medium">
                    {u.name} {self ? <span className="text-xs text-[var(--muted)]">({t.users.you})</span> : null}
                  </p>
                  <p className="text-xs text-[var(--muted)]">
                    {t.users.colLast}: {u.lastLogin ? new Date(u.lastLogin * 1000).toLocaleString("es") : t.users.never}
                  </p>
                </div>
                <RoleSelect
                  value={u.role}
                  label={fmt(t.users.role + " {name}", { name: u.name })}
                  onChange={(role) => void act(() => client!.updateUser(u.name, { role }), t.users.changed)}
                />
                {u.twoFactor ? <Chip size="sm" variant="soft" color="success">{t.users.twoFactor}</Chip> : null}
                <Chip size="sm" variant="soft" color={u.disabled ? "danger" : "success"}>{u.disabled ? t.users.disabled : t.users.active}</Chip>
                <div className="flex items-center">
                  <Button size="sm" variant="ghost" isIconOnly aria-label={`${t.users.resetPassword}: ${u.name}`} onPress={() => { setTarget(u); passwordDialog.open(); }}>
                    <KeyRound size={14} aria-hidden />
                  </Button>
                  {u.twoFactor ? (
                    <Button size="sm" variant="ghost" isIconOnly aria-label={`${t.users.resetTwoFactor}: ${u.name}`} onPress={() => { setTarget(u); resetDialog.open(); }}>
                      <ShieldOff size={14} aria-hidden />
                    </Button>
                  ) : null}
                  <Button
                    size="sm"
                    variant="ghost"
                    isDisabled={self}
                    onPress={() => void act(() => client!.updateUser(u.name, { disabled: !u.disabled }), t.users.changed)}
                  >
                    {u.disabled ? t.users.enable : t.users.disable}
                  </Button>
                  <Button size="sm" variant="ghost" isIconOnly isDisabled={self} aria-label={`${t.users.remove}: ${u.name}`} onPress={() => { setTarget(u); removeDialog.open(); }}>
                    <Trash2 size={14} aria-hidden />
                  </Button>
                </div>
              </li>
            );
          })}
        </ul>
      )}

      {client ? (
        <>
          <AddUser state={addDialog} onCreate={(name, pw, role) => act(() => client.addUser(name, pw, role), t.users.created)} />
          {passwordDialog.isOpen && target ? (
            <ResetPassword state={passwordDialog} user={target.name} onReset={(pw) => act(() => client.resetUserPassword(target.name, pw), t.users.passwordReset)} />
          ) : null}
          <Confirm state={removeDialog} title={t.users.remove} body={fmt(t.users.removeBody, { user: target?.name ?? "" })} action={t.users.remove} danger
            onConfirm={() => target && act(() => client.removeUser(target.name), t.users.removed)} />
          <Confirm state={resetDialog} title={t.users.resetTwoFactor} body={fmt(t.users.resetTwoFactorBody, { user: target?.name ?? "" })} action={t.users.resetTwoFactor}
            onConfirm={() => target && act(() => client.resetUserTwoFactor(target.name), t.users.twoFactorReset)} />
        </>
      ) : null}
    </div>
  );
}

function Confirm({ state, title, body, action, danger, onConfirm }: {
  state: ReturnType<typeof useOverlayState>; title: string; body: string; action: string; danger?: boolean; onConfirm: () => void;
}) {
  return (
    <AlertDialog isOpen={state.isOpen} onOpenChange={state.setOpen}>
      <AlertDialog.Backdrop>
        <AlertDialog.Container>
          <AlertDialog.Dialog>
            <AlertDialog.Header><AlertDialog.Heading>{title}</AlertDialog.Heading></AlertDialog.Header>
            <AlertDialog.Body><p>{body}</p></AlertDialog.Body>
            <AlertDialog.Footer>
              <Button variant="tertiary" onPress={state.close}>{t.users.cancel}</Button>
              <Button variant={danger ? "danger" : "primary"} onPress={() => { state.close(); onConfirm(); }}>{action}</Button>
            </AlertDialog.Footer>
          </AlertDialog.Dialog>
        </AlertDialog.Container>
      </AlertDialog.Backdrop>
    </AlertDialog>
  );
}

function AddUser({ state, onCreate }: { state: ReturnType<typeof useOverlayState>; onCreate: (name: string, pw: string, role: AgentRole) => Promise<void> }) {
  return state.isOpen ? <AddUserBody state={state} onCreate={onCreate} /> : null;
}

function AddUserBody({ state, onCreate }: { state: ReturnType<typeof useOverlayState>; onCreate: (name: string, pw: string, role: AgentRole) => Promise<void> }) {
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const [role, setRole] = useState<AgentRole>("operator");
  const [errors, setErrors] = useState<{ name?: string; password?: string }>({});
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const found: typeof errors = {};
    if (!name.trim() || /\s/.test(name)) found.name = t.users.name;
    if (password.length < MIN_PASSWORD) found.password = t.users.passwordHelp;
    setErrors(found);
    if (Object.keys(found).length) return;
    state.close();
    await onCreate(name.trim(), password, role);
  };
  return (
    <ResponsiveOverlay state={state} title={t.users.add} footer={<Button variant="primary" type="submit" form="user-add-form">{t.users.create}</Button>}>
      <Form id="user-add-form" onSubmit={submit} className="flex flex-col gap-4" validationBehavior="aria">
        <TextField value={name} onChange={setName} isInvalid={!!errors.name} autoFocus>
          <Label>{t.users.name}</Label>
          <Input autoComplete="off" />
          <FieldError>{errors.name ? t.users.name : ""}</FieldError>
        </TextField>
        <TextField type="password" value={password} onChange={setPassword} isInvalid={!!errors.password}>
          <Label>{t.users.password}</Label>
          <Input autoComplete="new-password" />
          <p className="text-xs text-[var(--muted)]">{t.users.passwordHelp}</p>
          <FieldError>{errors.password}</FieldError>
        </TextField>
        <div className="flex flex-col gap-1">
          <span className="text-sm font-medium">{t.users.role}</span>
          <RoleSelect value={role} onChange={setRole} label={t.users.role} />
        </div>
      </Form>
    </ResponsiveOverlay>
  );
}

function ResetPassword({ state, user, onReset }: { state: ReturnType<typeof useOverlayState>; user: string; onReset: (pw: string) => Promise<void> }) {
  const [password, setPassword] = useState("");
  const short = password.length > 0 && password.length < MIN_PASSWORD;
  return (
    <ResponsiveOverlay
      state={state}
      title={t.users.resetPassword}
      footer={<Button variant="primary" type="submit" form="user-pw-form" isDisabled={password.length < MIN_PASSWORD}>{t.users.save}</Button>}
    >
      <Form id="user-pw-form" className="flex flex-col gap-4" onSubmit={async (e) => { e.preventDefault(); state.close(); await onReset(password); }}>
        <p className="text-sm text-[var(--muted)]">{fmt(t.users.resetPasswordBody, { user })}</p>
        <TextField type="password" value={password} onChange={setPassword} isInvalid={short} autoFocus>
          <Label>{t.users.password}</Label>
          <Input autoComplete="new-password" />
          <FieldError>{short ? t.users.passwordHelp : ""}</FieldError>
        </TextField>
      </Form>
    </ResponsiveOverlay>
  );
}
