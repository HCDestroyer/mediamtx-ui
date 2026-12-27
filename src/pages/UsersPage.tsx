import { useCallback, useEffect, useState, type FormEvent } from "react";
import { AlertDialog, Button, Chip, EmptyState, FieldError, Form, Input, Label, Tabs, TextField, ToggleButton, toast, useOverlayState } from "@heroui/react";
import { KeyRound, Lock, Pencil, ShieldCheck, ShieldOff, ShieldPlus, Trash2, UserCheck, UserPlus, Users, UserX } from "lucide-react";
import { AgentError } from "../core/agent/api";
import type { AgentRole, AgentRoleId, AgentUser, AreaAccess, CustomRole } from "../core/agent/types";
import { Choice } from "../components/Choice";
import { RowMenu } from "../components/RowMenu";
import { NAV_ITEMS } from "../components/Sidebar";
import { ResponsiveOverlay } from "../components/ResponsiveOverlay";
import { useActiveAgent } from "../hooks/useAgentClient";
import { fmt, t } from "../i18n/es";
import { ErrorView, LoadingView } from "../components/StateViews";
import { hrefFor } from "../router";
import { useAccount } from "../store/account";
import { useAgentInfo } from "../store/agentInfo";

const ROLES: AgentRole[] = ["admin", "operator", "support", "tech", "viewer", "reseller"];
const MIN_PASSWORD = 8;

/** The areas a custom role opens, grouped as the menu groups them. */
const AREA_GROUPS: Array<{ id: "iptv" | "restream" | "radio" | "signal" | "watch"; areas: string[] }> = [
  { id: "iptv", areas: ["subscribers", "collections", "devices", "quality", "messages", "lineup", "audience", "iptvSettings"] },
  { id: "restream", areas: ["restream"] },
  { id: "radio", areas: ["radioStations"] },
  { id: "signal", areas: ["services", "channels", "multicast", "satellite", "softcam", "play"] },
  { id: "watch", areas: ["connections", "system", "audit"] },
];

function areaLabel(key: string): string {
  if (key === "restream") return t.nav.groupRestream; // its three pages go together
  return NAV_ITEMS.find((i) => i.key === key)?.label ?? key;
}

function errorText(error: unknown): string {
  if (error instanceof AgentError) {
    if (error.status === 409 && /administrator/i.test(error.detail ?? "")) return t.users.lastAdmin;
    if (error.status === 409 && /assigned/i.test(error.detail ?? "")) return t.users.rolesTab.inUse;
    if (error.status === 409 && /role with that name/i.test(error.detail ?? "")) return t.users.rolesTab.exists;
    if (error.status === 409) return t.users.exists;
    if (error.detail) return error.detail;
  }
  return t.users.failed;
}

/**
 * The roles as a list to pick one from, each with what it allows in plain words: the text wraps instead of overflowing a
 * narrow dropdown, and the choice of privileges is read, not guessed from a name.
 */
function RolePicker({ value, onChange, label, custom }: {
  value: AgentRoleId; onChange: (r: AgentRoleId) => void; label: string; custom: CustomRole[];
}) {
  const options: Array<{ id: AgentRoleId; name: string; help: string; custom?: boolean }> = [
    ...ROLES.map((r) => ({ id: r as AgentRoleId, name: t.account.roles[r], help: t.account.roleHelp[r] })),
    ...custom.map((r) => ({ id: r.id as AgentRoleId, name: r.name, help: roleSummary(r), custom: true })),
  ];
  return (
    <Choice<AgentRoleId> aria-label={label} value={value} onChange={onChange} isDetached orientation="vertical" className="flex w-full flex-col items-stretch gap-1.5" data-testid="role-picker">
      {options.map((o) => {
        const on = o.id === value;
        return (
          <ToggleButton key={o.id} id={o.id} data-testid={`role-option-${o.id}`}
            className={`plain flex min-w-0 items-start gap-3 rounded-xl border px-3 py-2 text-left transition-colors ${on
              ? "border-[var(--accent)] bg-[color-mix(in_oklab,var(--accent)_10%,transparent)]" : "border-[var(--border)] bg-[var(--surface)] hover:bg-[var(--surface-secondary)]"}`}>
            <span className={`mt-0.5 grid size-4 shrink-0 place-items-center rounded-full border-2 ${on ? "border-[var(--accent)]" : "border-[var(--muted)]"}`} aria-hidden>
              {on ? <span className="size-2 rounded-full bg-[var(--accent)]" /> : null}
            </span>
            <span className="flex min-w-0 flex-col">
              <span className="flex items-center gap-1.5 text-sm font-medium">{o.custom ? <ShieldCheck size={13} aria-hidden className="text-[var(--accent)]" /> : null}{o.name}</span>
              <span className="break-words text-xs text-[var(--muted)]">{o.help}</span>
            </span>
          </ToggleButton>
        );
      })}
    </Choice>
  );
}

/** The name of a role, fixed or custom, as the list shows it. */
function roleLabel(id: string, custom: CustomRole[]): string {
  return (t.account.roles as Record<string, string>)[id] ?? custom.find((r) => r.id === id)?.name ?? id;
}

function roleSummary(r: CustomRole): string {
  const v = Object.values(r.areas);
  return fmt(t.users.rolesTab.summary, { write: v.filter((x) => x === "write").length, read: v.filter((x) => x === "read").length });
}

export default function UsersPage() {
  const { client } = useActiveAgent();
  const me = useAccount((s) => s.user);
  const restream = useAgentInfo((s) => Boolean(s.modules?.includes("restream")));
  const [users, setUsers] = useState<AgentUser[] | null>(null);
  const [roles, setRoles] = useState<CustomRole[]>([]);
  const [tab, setTab] = useState<"users" | "roles">("users");
  const [problem, setProblem] = useState<"forbidden" | "error" | null>(null);
  const [target, setTarget] = useState<AgentUser | null>(null);
  const [editingRole, setEditingRole] = useState<CustomRole | null>(null);
  const [removingRole, setRemovingRole] = useState<CustomRole | null>(null);
  const addDialog = useOverlayState();
  const passwordDialog = useOverlayState();
  const removeDialog = useOverlayState();
  const resetDialog = useOverlayState();
  const roleDialog = useOverlayState();
  const roleRemoveDialog = useOverlayState();
  const roleChangeDialog = useOverlayState();

  const load = useCallback(async () => {
    if (!client) return;
    try {
      const [list, r] = await Promise.all([client.users(), client.roles().catch(() => ({ areas: [], roles: [] as CustomRole[] }))]);
      setUsers(list);
      setRoles(r.roles);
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
  const roleName = (id: string) => roles.find((r) => r.id === id)?.name;

  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-5">
      <div className="flex flex-wrap items-start gap-3">
        <div className="min-w-[14rem] flex-1">
          <h1 className="page-title">{t.users.title}</h1>
          <p className="text-sm text-[var(--muted)]">{t.users.subtitle}</p>
        </div>
        {tab === "users" ? (
          <Button variant="primary" onPress={addDialog.open} isDisabled={!users}>
            <UserPlus size={16} aria-hidden /> {t.users.add}
          </Button>
        ) : (
          <Button variant="primary" onPress={() => { setEditingRole(null); roleDialog.open(); }} isDisabled={!users}>
            <ShieldPlus size={16} aria-hidden /> {t.users.rolesTab.add}
          </Button>
        )}
      </div>

      <Tabs selectedKey={tab} onSelectionChange={(key) => setTab(key as typeof tab)} className="gap-5">
        <Tabs.ListContainer className="w-fit max-w-full">
          <Tabs.List aria-label={t.users.title}>
            {(["users", "roles"] as const).map((id) => (
              <Tabs.Tab key={id} id={id} data-testid={`users-tab-${id}`} className="gap-2 px-4">
                {id === "users" ? <Users size={15} aria-hidden /> : <ShieldCheck size={15} aria-hidden />}
                {t.users.tabs[id]}
                <span className="rounded-full bg-[var(--surface-secondary)] px-1.5 text-xs tabular-nums">{id === "users" ? users?.length ?? "" : roles.length}</span>
                <Tabs.Indicator />
              </Tabs.Tab>
            ))}
          </Tabs.List>
        </Tabs.ListContainer>
        <Tabs.Panel id={tab} className="p-0">
          {!client ? (
            <EmptyState className="py-16 text-center text-sm text-[var(--muted)]">
              {t.users.noServer} <a href={hrefFor({ name: "servers" })} className="underline">{t.play.noAgentAction}</a>
            </EmptyState>
          ) : problem ? (
            <ErrorView title={problem === "forbidden" ? t.users.forbidden : t.users.loadFailed} kind={problem === "forbidden" ? "forbidden" : "offline"} onRetry={load} />
          ) : !users ? (
            <LoadingView rows={4} />
          ) : tab === "users" ? (
            <ul className="flex flex-col gap-2" data-testid="user-list">
              {users.map((u) => {
                const self = u.name === me?.name;
                return (
                  <li key={u.name} className="flex flex-wrap items-center gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] px-4 py-3" data-testid={`user-${u.name}`}>
                    <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-[var(--surface-secondary)] text-sm font-bold uppercase text-[var(--muted)]" aria-hidden>{u.name.slice(0, 2)}</span>
                    <div className="min-w-0 flex-1 basis-40">
                      <p className="flex flex-wrap items-center gap-2 font-semibold">
                        <span className="truncate">{u.name}</span>
                        {self ? <span className="text-xs font-normal text-[var(--muted)]">({t.users.you})</span> : null}
                        {u.twoFactor ? <Chip size="sm" variant="soft" color="success">{t.users.twoFactor}</Chip> : null}
                        {u.disabled ? <Chip size="sm" variant="soft" color="danger">{t.users.disabled}</Chip> : null}
                      </p>
                      <p className="text-xs text-[var(--muted)]">
                        {fmt(t.users.lastAccess, { when: u.lastLogin ? new Date(u.lastLogin * 1000).toLocaleString("es") : t.users.never })}
                      </p>
                    </div>
                    <Chip size="sm" variant="soft" color={u.role === "admin" ? "accent" : "default"} className="shrink-0" data-testid={`user-role-${u.name}`}>
                      {u.role.startsWith("custom:") ? <ShieldCheck size={12} aria-hidden /> : null}{roleLabel(u.role, roles)}
                    </Chip>
                    <RowMenu label={fmt(t.users.more, { name: u.name })} actions={[
                      !self && { id: "role", label: t.users.changeRole, icon: ShieldCheck, onAction: () => { setTarget(u); roleChangeDialog.open(); } },
                      { id: "pass", label: t.users.resetPassword, icon: KeyRound, onAction: () => { setTarget(u); passwordDialog.open(); } },
                      u.twoFactor && { id: "2fa", label: t.users.resetTwoFactor, icon: ShieldOff, onAction: () => { setTarget(u); resetDialog.open(); } },
                      !self && { id: "toggle", label: u.disabled ? t.users.enable : t.users.disable, icon: u.disabled ? UserCheck : UserX,
                        onAction: () => void act(() => client!.updateUser(u.name, { disabled: !u.disabled }), t.users.changed) },
                      !self && { id: "remove", label: t.users.remove, icon: Trash2, danger: true, onAction: () => { setTarget(u); removeDialog.open(); } },
                    ]} />
                  </li>
                );
              })}
            </ul>
          ) : (
            <div className="flex flex-col gap-5" data-testid="roles-view">
              <p className="max-w-2xl text-sm text-[var(--muted)]">{t.users.rolesTab.intro}</p>
              <section className="flex flex-col gap-2">
                <h2 className="text-sm font-semibold">{t.users.rolesTab.custom}</h2>
                {roles.length === 0 ? (
                  <div className="flex flex-col items-center gap-2 rounded-2xl border border-dashed border-[var(--border)] bg-[var(--surface)] px-6 py-8 text-center">
                    <ShieldPlus size={22} aria-hidden className="text-[var(--muted)]" />
                    <p className="font-semibold">{t.users.rolesTab.none}</p>
                    <p className="text-sm text-[var(--muted)]">{t.users.rolesTab.noneHelp}</p>
                  </div>
                ) : (
                  <ul className="grid gap-2 sm:grid-cols-2">
                    {roles.map((r) => {
                      const n = users.filter((u) => u.role === r.id).length;
                      return (
                        <li key={r.id} className="flex flex-col gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4" data-testid={`role-${r.id}`}>
                          <div className="flex items-start gap-3">
                            <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-[color-mix(in_oklab,var(--accent)_15%,transparent)] text-[var(--accent)]"><ShieldCheck size={18} aria-hidden /></span>
                            <div className="min-w-0 flex-1">
                              <p className="truncate font-semibold">{r.name}</p>
                              <p className="text-xs text-[var(--muted)]">{roleSummary(r)} · {fmt(t.users.rolesTab.users, { n })}</p>
                            </div>
                            <RowMenu label={fmt(t.users.more, { name: r.name })} actions={[
                              { id: "edit", label: t.users.rolesTab.edit, icon: Pencil, onAction: () => { setEditingRole(r); roleDialog.open(); } },
                              { id: "remove", label: t.users.rolesTab.remove, icon: Trash2, danger: true, onAction: () => { setRemovingRole(r); roleRemoveDialog.open(); } },
                            ]} />
                          </div>
                          <ul className="flex flex-wrap gap-1.5">
                            {Object.entries(r.areas).map(([a, v]) => (
                              <li key={a}><Chip size="sm" variant="soft" color={v === "write" ? "accent" : "default"}>{areaLabel(a)}{v === "read" ? ` · ${t.users.rolesTab.read}` : ""}</Chip></li>
                            ))}
                          </ul>
                        </li>
                      );
                    })}
                  </ul>
                )}
              </section>
              <section className="flex flex-col gap-2">
                <h2 className="text-sm font-semibold">{t.users.rolesTab.fixed}</h2>
                <ul className="grid gap-2 sm:grid-cols-2">
                  {ROLES.map((r) => (
                    <li key={r} className="flex items-start gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface)] p-4">
                      <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-[var(--surface-secondary)] text-[var(--muted)]"><Lock size={16} aria-hidden /></span>
                      <div className="min-w-0">
                        <p className="font-semibold">{t.account.roles[r]} <span className="text-xs font-normal text-[var(--muted)]">· {fmt(t.users.rolesTab.users, { n: users.filter((u) => u.role === r).length })}</span></p>
                        <p className="text-xs text-[var(--muted)]">{t.account.roleHelp[r]}</p>
                      </div>
                    </li>
                  ))}
                </ul>
              </section>
            </div>
          )}
        </Tabs.Panel>
      </Tabs>

      {client ? (
        <>
          <AddUser state={addDialog} custom={roles} onCreate={(name, pw, role, confirm) => act(() => client.addUser(name, pw, role, confirm), t.users.created)} />
          {roleChangeDialog.isOpen && target ? (
            <ChangeRole key={target.name} state={roleChangeDialog} user={target} custom={roles}
              onChange={async (role, confirm) => {
                await client.updateUser(target.name, { role, confirmPassword: confirm });
                toast.success(fmt(t.users.roleChanged, { user: target.name, role: roleLabel(role, roles) }));
                await load();
              }} />
          ) : null}
          {passwordDialog.isOpen && target ? (
            <ResetPassword state={passwordDialog} user={target.name} onReset={(pw) => act(() => client.resetUserPassword(target.name, pw), t.users.passwordReset)} />
          ) : null}
          {roleDialog.isOpen ? (
            <RoleEditor key={editingRole?.id ?? "new"} state={roleDialog} role={editingRole}
              onSave={(r) => act(() => client.putRole(r), t.users.rolesTab.saved)} />
          ) : null}
          <Confirm state={removeDialog} title={t.users.remove} body={[fmt(t.users.removeBody, { user: target?.name ?? "" }), restream ? t.users.removeRestream : ""].join(" ").trim()} action={t.users.remove} danger
            onConfirm={() => target && act(() => client.removeUser(target.name), t.users.removed)} />
          <Confirm state={resetDialog} title={t.users.resetTwoFactor} body={fmt(t.users.resetTwoFactorBody, { user: target?.name ?? "" })} action={t.users.resetTwoFactor}
            onConfirm={() => target && act(() => client.resetUserTwoFactor(target.name), t.users.twoFactorReset)} />
          <Confirm state={roleRemoveDialog} title={t.users.rolesTab.remove} body={fmt(t.users.rolesTab.removeBody, { name: removingRole?.name ?? roleName("") ?? "" })} action={t.users.remove} danger
            onConfirm={() => removingRole && act(() => client.removeRole(removingRole.id), t.users.rolesTab.removed)} />
        </>
      ) : null}
    </div>
  );
}

/** Name and, per area, closed / read only / read and write, in the menu's groups. */
function RoleEditor({ state, role, onSave }: {
  state: ReturnType<typeof useOverlayState>; role: CustomRole | null; onSave: (r: { id?: string; name: string; areas: Record<string, AreaAccess> }) => Promise<void>;
}) {
  const R = t.users.rolesTab;
  const [name, setName] = useState(role?.name ?? "");
  const [areas, setAreas] = useState<Record<string, AreaAccess>>(role?.areas ?? {});
  const [tried, setTried] = useState(false);
  const bad = !name.trim() || name.trim().length > 40;
  const setAll = (v: AreaAccess) => setAreas(Object.fromEntries(AREA_GROUPS.flatMap((g) => g.areas).map((a) => [a, v])));
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setTried(true);
    if (bad) return;
    state.close();
    await onSave({ id: role?.id, name: name.trim(), areas });
  };
  return (
    <ResponsiveOverlay state={state} size="xl" title={role ? R.edit : R.add} footer={<Button variant="primary" type="submit" form="role-form">{t.users.save}</Button>}>
      <Form id="role-form" onSubmit={submit} className="flex min-w-0 flex-col gap-5" validationBehavior="aria">
        <TextField value={name} onChange={setName} isInvalid={tried && bad} autoFocus>
          <Label>{R.name}</Label>
          <Input fullWidth placeholder={R.namePlaceholder} maxLength={40} />
          <FieldError>{tried && bad ? R.name : ""}</FieldError>
        </TextField>
        <div className="flex flex-col gap-1">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-sm font-semibold">{R.areas}</h3>
            <div className="flex gap-1">
              <Button size="sm" variant="ghost" onPress={() => setAll("read")}>{R.allRead}</Button>
              <Button size="sm" variant="ghost" onPress={() => setAll("none")}>{R.allNone}</Button>
            </div>
          </div>
          <p className="text-xs text-[var(--muted)]">{R.areasHelp}</p>
        </div>
        {AREA_GROUPS.map((g) => (
          <fieldset key={g.id} className="flex min-w-0 flex-col gap-1 rounded-2xl border border-[var(--border)] bg-[var(--surface-secondary)] p-2">
            <legend className="px-2 text-xs font-semibold uppercase tracking-wide text-[var(--muted)]">{R.groups[g.id]}</legend>
            {g.areas.map((a) => {
              const v = areas[a] ?? "none";
              return (
                <div key={a} className="flex flex-wrap items-center justify-between gap-2 rounded-xl bg-[var(--surface)] px-3 py-2" data-testid={`role-area-${a}`}>
                  <span className="text-sm font-medium">{areaLabel(a)}</span>
                  <Choice<AreaAccess> aria-label={areaLabel(a)} value={v} onChange={(opt) => setAreas({ ...areas, [a]: opt })} isDetached
                    className="flex gap-1 rounded-lg bg-[var(--surface-secondary)] p-0.5">
                    {(["none", "read", "write"] as const).map((opt) => (
                      <ToggleButton key={opt} id={opt}
                        className={`plain rounded-md px-2.5 py-1 text-xs font-semibold transition-colors ${v === opt
                          ? opt === "write" ? "bg-[var(--accent)] text-[var(--accent-foreground)]" : opt === "read" ? "bg-[var(--surface)] text-[var(--foreground)] shadow-sm" : "bg-[var(--surface)] text-[var(--muted)] shadow-sm"
                          : "text-[var(--muted)] hover:text-[var(--foreground)]"}`}>
                        {opt === "none" ? R.none_ : opt === "read" ? R.read : R.write}
                      </ToggleButton>
                    ))}
                  </Choice>
                </div>
              );
            })}
          </fieldset>
        ))}
      </Form>
    </ResponsiveOverlay>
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

type CreateUser = (name: string, pw: string, role: AgentRoleId, confirmPassword?: string) => Promise<void>;

function AddUser({ state, custom, onCreate }: { state: ReturnType<typeof useOverlayState>; custom: CustomRole[]; onCreate: CreateUser }) {
  return state.isOpen ? <AddUserBody state={state} custom={custom} onCreate={onCreate} /> : null;
}

function AddUserBody({ state, custom, onCreate }: { state: ReturnType<typeof useOverlayState>; custom: CustomRole[]; onCreate: CreateUser }) {
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const [role, setRole] = useState<AgentRoleId>("operator");
  const [confirm, setConfirm] = useState("");
  const [errors, setErrors] = useState<{ name?: string; password?: string; confirm?: string }>({});
  const needsApproval = role === "admin";
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const found: typeof errors = {};
    if (!name.trim() || /\s/.test(name)) found.name = t.users.name;
    if (password.length < MIN_PASSWORD) found.password = t.users.passwordHelp;
    if (needsApproval && !confirm) found.confirm = t.users.approveNeeded;
    setErrors(found);
    if (Object.keys(found).length) return;
    state.close();
    await onCreate(name.trim(), password, role, needsApproval ? confirm : undefined);
  };
  const group = "flex min-w-0 flex-col gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface-secondary)] p-4";
  return (
    <ResponsiveOverlay state={state} title={t.users.add} footer={<Button variant="primary" type="submit" form="user-add-form">{t.users.create}</Button>}>
      <Form id="user-add-form" onSubmit={submit} className="flex min-w-0 flex-col gap-4" validationBehavior="aria">
        <section className={group}>
          <div>
            <h3 className="text-sm font-semibold">{t.users.groupWho}</h3>
            <p className="text-xs text-[var(--muted)]">{t.users.groupWhoHelp}</p>
          </div>
          <TextField value={name} onChange={setName} isInvalid={!!errors.name} autoFocus>
            <Label>{t.users.name}</Label>
            <Input fullWidth autoComplete="off" />
            <FieldError>{errors.name ? t.users.name : ""}</FieldError>
          </TextField>
          <TextField type="password" value={password} onChange={setPassword} isInvalid={!!errors.password}>
            <Label>{t.users.password}</Label>
            <Input fullWidth autoComplete="new-password" />
            <p className="text-xs text-[var(--muted)]">{t.users.passwordHelp}</p>
            <FieldError>{errors.password}</FieldError>
          </TextField>
        </section>
        <section className={group}>
          <div>
            <h3 className="text-sm font-semibold">{t.users.groupRole}</h3>
            <p className="text-xs text-[var(--muted)]">{t.users.groupRoleHelp}</p>
          </div>
          <RolePicker value={role} onChange={setRole} label={t.users.role} custom={custom} />
        </section>
        {needsApproval ? (
          <section className={group}>
            <div>
              <h3 className="text-sm font-semibold">{t.users.approveTitle}</h3>
              <p className="text-xs text-[var(--muted)]">{t.users.approveAdmin}</p>
            </div>
            <TextField type="password" value={confirm} onChange={setConfirm} isInvalid={!!errors.confirm}>
              <Label>{t.users.approvePassword}</Label>
              <Input fullWidth autoComplete="current-password" />
              <FieldError>{errors.confirm}</FieldError>
            </TextField>
          </section>
        ) : null}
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

/**
 * Changing someone's role: the current one, the new one with what it allows, and the acting administrator's own
 * password to approve it (the server checks it too, so the list alone can never change privileges).
 */
function ChangeRole({ state, user, custom, onChange }: {
  state: ReturnType<typeof useOverlayState>; user: AgentUser; custom: CustomRole[];
  onChange: (role: AgentRoleId, confirmPassword: string) => Promise<void>;
}) {
  const [role, setRole] = useState<AgentRoleId>(user.role as AgentRoleId);
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const same = role === user.role;
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (same) return;
    if (!confirm) return setError(t.users.approveNeeded);
    setPending(true);
    try {
      await onChange(role, confirm);
      state.close();
    } catch (e) {
      setError(e instanceof AgentError && e.status === 403 ? t.users.approveWrong : errorText(e));
    } finally {
      setPending(false);
    }
  };
  const group = "flex min-w-0 flex-col gap-3 rounded-2xl border border-[var(--border)] bg-[var(--surface-secondary)] p-4";
  return (
    <ResponsiveOverlay state={state} title={fmt(t.users.changeRoleTitle, { user: user.name })}
      footer={<Button variant="primary" type="submit" form="user-role-form" isDisabled={same} isPending={pending}>{t.users.changeRoleAction}</Button>}>
      <Form id="user-role-form" onSubmit={submit} className="flex min-w-0 flex-col gap-4" validationBehavior="aria" data-testid="change-role">
        <p className="text-sm">{fmt(t.users.currentRole, { role: roleLabel(user.role, custom) })}</p>
        <section className={group}>
          <h3 className="text-sm font-semibold">{t.users.newRole}</h3>
          <RolePicker value={role} onChange={(r) => { setRole(r); setError(""); }} label={t.users.newRole} custom={custom} />
        </section>
        <section className={group}>
          <div>
            <h3 className="text-sm font-semibold">{t.users.approveTitle}</h3>
            <p className="text-xs text-[var(--muted)]">{t.users.approveRole}</p>
          </div>
          <TextField type="password" value={confirm} onChange={(v) => { setConfirm(v); setError(""); }} isInvalid={!!error} isDisabled={same}>
            <Label>{t.users.approvePassword}</Label>
            <Input fullWidth autoComplete="current-password" />
            <FieldError>{error}</FieldError>
          </TextField>
        </section>
      </Form>
    </ResponsiveOverlay>
  );
}
