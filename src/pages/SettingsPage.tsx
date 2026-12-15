import { useRef, useState } from "react";
import { Button, Card, Label, ListBox, Select, toast, useOverlayState } from "@heroui/react";
import { Download, Upload } from "lucide-react";
import { AgentPasswordOverlay } from "../components/AgentPasswordOverlay";
import { SecuritySettings } from "../components/auth/SecuritySettings";
import { downloadText } from "../core/download";
import { shareText } from "../core/native";
import { exportServers, parseImport } from "../core/serversIO";
import { SwitchField } from "../components/SwitchField";
import { fmt, t } from "../i18n/es";
import { hrefFor } from "../router";
import { POLL_INTERVALS_MS, usePrefs, type PollIntervalMs, type ThemePref } from "../store/prefs";
import { useServers } from "../store/servers";
import { useActiveAgent } from "../hooks/useAgentClient";
import { NodeConfigCard } from "../components/NodeConfigCard";
import { SlateCard } from "../components/SlateCard";
import { TunnelsCard } from "../components/TunnelsCard";
import { NodeMetricsCard } from "../components/NodeMetricsCard";
import { useAccount } from "../store/account";
import { PageSections, useSection, type PageSection } from "../components/PageSections";

const THEMES: Array<{ id: ThemePref; label: string }> = [
  { id: "system", label: t.settings.themeSystem },
  { id: "light", label: t.settings.themeLight },
  { id: "dark", label: t.settings.themeDark },
];

/** Triggers a browser download. The Android build will use the Share sheet instead. */
const download = (filename: string, text: string): void => downloadText(filename, text, "application/json");

export default function SettingsPage() {
  const theme = usePrefs((s) => s.theme);
  const setTheme = usePrefs((s) => s.setTheme);
  const interval = usePrefs((s) => s.pollIntervalMs);
  const setInterval_ = usePrefs((s) => s.setPollIntervalMs);
  const servers = useServers((s) => s.servers);
  const addServers = useServers((s) => s.addServers);
  const [includePasswords, setIncludePasswords] = useState(false);
  const fileInput = useRef<HTMLInputElement>(null);
  const { server, agent, client } = useActiveAgent();
  const updateServer = useServers((s) => s.updateServer);
  const passwordDialog = useOverlayState();
  const account = useAccount();
  // Only administrators can export or import the whole node (the API token counts as one: it has no account to ask).
  const canNodeConfig = Boolean(client) && (account.status !== "ready" || account.user?.role === "admin");
  const agentUser = server && !server.demo ? agent?.username : undefined;
  const [section, setSection] = useSection("settings", [
    "general", "security", ...(client ? ["slate"] : []), ...(canNodeConfig && client ? ["tunnels", "node"] : []), "backup",
  ]);

  const doExport = async () => {
    const text = exportServers(servers, includePasswords);
    // In the Android app a file download goes nowhere useful: hand the JSON to the share sheet instead.
    if (!(await shareText(t.settings.shareTitle, text, t.settings.shareDialog).catch(() => false))) download("nodo-servers.json", text);
    toast.success(t.settings.exported);
  };

  const doImport = async (file: File) => {
    try {
      const { servers: incoming, warnings } = parseImport(
        await file.text(),
        new Set(useServers.getState().servers.map((s) => s.id)),
      );
      if (incoming.length === 0) {
        toast.warning(t.settings.importedNone);
        return;
      }
      addServers(incoming);
      toast.success(fmt(t.settings.imported, { n: incoming.length }), {
        description: warnings.length ? fmt(t.settings.importWarnings, { n: warnings.length }) : undefined,
      });
    } catch {
      toast.danger(t.settings.importFailed);
    }
  };

  // The shortcuts to other pages, once a card each, are one card with a row per page.
  const shortcuts = [
    { title: t.settings.mediamtxConfig, help: t.settings.mediamtxConfigHelp, href: hrefFor({ name: "config" }) },
    { title: t.settings.play, help: t.settings.playHelp, href: hrefFor({ name: "play" }) },
    { title: t.settings.system, help: t.settings.systemHelp, href: hrefFor({ name: "system" }) },
    { title: t.settings.binaries, help: t.settings.binariesHelp, href: hrefFor({ name: "binaries" }) },
  ];
  const sections: PageSection[] = [
    { id: "general", label: t.settings.sections.general, content: (<>
          {server && agentUser && agent && client ? (
            <Card>
              <Card.Content className="flex flex-row items-center gap-3">
                <div className="min-w-0 flex-1">
                  <p className="font-semibold">{t.agentAccount.title}</p>
                  <p className="truncate text-xs text-[var(--muted)]">
                    {fmt(t.agentAccount.help, { server: server.name })} {fmt(t.agentAccount.user, { user: agentUser })}
                  </p>
                </div>
                <Button size="sm" variant="secondary" onPress={passwordDialog.open}>
                  {t.agentAccount.change}
                </Button>
              </Card.Content>
              <AgentPasswordOverlay
                state={passwordDialog}
                username={agentUser}
                onChange={async (current, next) => {
                  // The stored credentials must match the agent's, or the next request logs in with the old password.
                  await client.changePassword(current, next);
                  const { id: _id, ...draft } = server;
                  // With the gateway the agent password is also the one the panel sends to MediaMTX.
                  updateServer(server.id, { ...draft, ...(draft.viaAgent ? { password: next } : {}), agent: { ...agent, password: next } });
                  toast.success(t.agentAccount.changed);
                }}
              />
            </Card>
          ) : null}

          <Card>
            <Card.Header>
              <Card.Title>{t.settings.appearance}</Card.Title>
            </Card.Header>
            <Card.Content className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <Select
                selectedKey={theme}
                onSelectionChange={(key) => setTheme(String(key) as ThemePref)}
                aria-label={t.settings.theme}
              >
                <Label>{t.settings.theme}</Label>
                <Select.Trigger>
                  <Select.Value />
                  <Select.Indicator />
                </Select.Trigger>
                <Select.Popover>
                  <ListBox>
                    {THEMES.map((item) => (
                      <ListBox.Item key={item.id} id={item.id} textValue={item.label}>
                        {item.label}
                        <ListBox.ItemIndicator />
                      </ListBox.Item>
                    ))}
                  </ListBox>
                </Select.Popover>
              </Select>

              <Select
                selectedKey={String(interval)}
                onSelectionChange={(key) => setInterval_(Number(key) as PollIntervalMs)}
                aria-label={t.settings.refresh}
              >
                <Label>{t.settings.refresh}</Label>
                <Select.Trigger>
                  <Select.Value />
                  <Select.Indicator />
                </Select.Trigger>
                <Select.Popover>
                  <ListBox>
                    {POLL_INTERVALS_MS.map((ms) => {
                      const label = fmt(t.settings.seconds, { n: ms / 1000 });
                      return (
                        <ListBox.Item key={ms} id={String(ms)} textValue={label}>
                          {label}
                          <ListBox.ItemIndicator />
                        </ListBox.Item>
                      );
                    })}
                  </ListBox>
                </Select.Popover>
              </Select>
              <p className="text-xs text-[var(--muted)] sm:col-span-2">{t.settings.refreshHelp}</p>
            </Card.Content>
          </Card>

      <Card>
        <Card.Header>
          <Card.Title>{t.settings.otherPages}</Card.Title>
        </Card.Header>
        <Card.Content className="flex flex-col divide-y divide-[var(--border)]">
          {shortcuts.map((link) => (
            <div key={link.href} className="flex flex-row items-center gap-3 py-3 first:pt-0 last:pb-0">
              <div className="min-w-0 flex-1">
                <p className="font-semibold">{link.title}</p>
                <p className="text-xs text-[var(--muted)]">{link.help}</p>
              </div>
              <a href={link.href} className="rounded-xl bg-[var(--surface-secondary)] px-3 py-2 text-sm font-medium">
                {t.settings.open}
              </a>
            </div>
          ))}
        </Card.Content>
      </Card>
    </>) },
    { id: "security", label: t.settings.sections.security, content: <SecuritySettings /> },
    ...(client ? [{ id: "slate", label: t.settings.sections.slate, content: <SlateCard client={client} canEdit={canNodeConfig} /> }] : []),
    ...(canNodeConfig && client ? [
      { id: "tunnels", label: t.settings.sections.tunnels, content: (
        <>
          <TunnelsCard client={client} />
          <NodeMetricsCard client={client} />
        </>
      ) },
      { id: "node", label: t.settings.sections.node, content: <NodeConfigCard client={client} /> },
    ] : []),
    { id: "backup", label: t.settings.sections.backup, content: (
          <Card>
            <Card.Header>
              <Card.Title>{t.settings.backup}</Card.Title>
            </Card.Header>
            <Card.Content className="flex flex-col gap-4">
              <SwitchField label={t.settings.includePasswords} help={t.settings.includePasswordsHelp} isSelected={includePasswords} onChange={setIncludePasswords} />
              <div className="flex flex-wrap gap-2">
                <Button variant="secondary" onPress={doExport} isDisabled={servers.length === 0}>
                  <Download size={16} aria-hidden />
                  {t.settings.export}
                </Button>
                <Button variant="secondary" onPress={() => fileInput.current?.click()}>
                  <Upload size={16} aria-hidden />
                  {t.settings.import}
                </Button>
                <input
                  ref={fileInput}
                  type="file"
                  accept="application/json,.json"
                  hidden
                  onChange={(event) => {
                    const file = event.target.files?.[0];
                    if (file) void doImport(file);
                    event.target.value = "";
                  }}
                />
              </div>
            </Card.Content>
          </Card>
    ) },
  ];

  return (
    <div className="flex max-w-2xl flex-col gap-5">
      <h1 className="text-2xl font-bold tracking-tight">{t.settings.title}</h1>
      <PageSections sections={sections} selected={section} onSelect={setSection} label={t.settings.title} />
    </div>
  );
}
