import { Chip, Spinner } from "@heroui/react";
import { Wifi, WifiOff } from "lucide-react";
import { fmt, t } from "../i18n/es";
import { useActiveServer } from "../hooks/useActiveConnection";
import { withoutTv } from "../core/product";
import { useAgentInfo } from "../store/agentInfo";
import { useIsReseller } from "../hooks/useIsReseller";

/** The chip's words: read on screen from sm up; on a phone the icon and the chip's colour say it, the words stay for
 * screen readers and as the chip's tooltip. */
function Words({ children, title }: { children: string; title?: string }) {
  return <span className="tabular sr-only sm:not-sr-only" title={title}>{children}</span>;
}

/** Header chip with the active network and its latency. */
export function ConnectionChip() {
  const { server, connection } = useActiveServer();
  // The «Servicio» and «Radio» editions have no MediaMTX by design: their 503 behind /mediamtx is not a problem.
  // Nor for a reseller, who only sells lines.
  const service = useAgentInfo((s) => withoutTv(s.modules));
  const reseller = useIsReseller();
  if (!server) {
    return (
      <Chip size="sm" variant="soft">
        {t.connection.none}
      </Chip>
    );
  }
  switch (connection.status) {
    case "online": {
      const network = connection.active ? t.network[connection.active.endpoint.type] : "";
      return (
        <Chip size="sm" color="success" variant="soft">
          <Wifi size={14} aria-hidden />
          <Words>{fmt(t.connection.online, { network, ms: connection.active?.latencyMs ?? 0 })}</Words>
        </Chip>
      );
    }
    case "degraded": {
      // Nodo answers, MediaMTX behind it does not (503), or the server returned another error.
      const network = connection.active ? t.network[connection.active.endpoint.type] : "";
      const code = connection.active?.status;
      if (code === 503 && (service || reseller)) {
        return (
          <Chip size="sm" color="success" variant="soft">
            <Wifi size={14} aria-hidden />
            <Words>{network || t.connection.connected}</Words>
          </Chip>
        );
      }
      const text = code === 503 ? t.connection.noMediamtx : fmt(t.connection.serverError, { code: code ?? "?" });
      return (
        <Chip size="sm" color="warning" variant="soft">
          <Wifi size={14} aria-hidden />
          <Words title={code === 503 ? t.connection.noMediamtxHint : undefined}>{network ? `${network} · ${text}` : text}</Words>
        </Chip>
      );
    }
    case "auth-error":
      return (
        <Chip size="sm" color="warning" variant="soft">
          <WifiOff size={14} aria-hidden />
          <Words>{t.connection.authError}</Words>
        </Chip>
      );
    case "offline":
      return (
        <Chip size="sm" color="danger" variant="soft">
          <WifiOff size={14} aria-hidden />
          <Words>{t.connection.offline}</Words>
        </Chip>
      );
    default:
      return (
        <Chip size="sm" variant="soft">
          <Spinner size="sm" />
          <Words>{t.connection.resolving}</Words>
        </Chip>
      );
  }
}
