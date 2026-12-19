import { Chip, Spinner } from "@heroui/react";
import { Wifi, WifiOff } from "lucide-react";
import { fmt, t } from "../i18n/es";
import { useActiveServer } from "../hooks/useActiveConnection";
import { useAgentInfo } from "../store/agentInfo";

/** Header chip with the active network and its latency. */
export function ConnectionChip() {
  const { server, connection } = useActiveServer();
  // The «Servicio» edition has no MediaMTX by design: its 503 behind /mediamtx is not a problem.
  const service = useAgentInfo((s) => Boolean(s.modules?.includes("service")));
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
          <span className="tabular">
            {fmt(t.connection.online, { network, ms: connection.active?.latencyMs ?? 0 })}
          </span>
        </Chip>
      );
    }
    case "degraded": {
      // Nodo answers, MediaMTX behind it does not (503), or the server returned another error.
      const network = connection.active ? t.network[connection.active.endpoint.type] : "";
      const code = connection.active?.status;
      if (code === 503 && service) {
        return (
          <Chip size="sm" color="success" variant="soft">
            <Wifi size={14} aria-hidden />
            <span>{network || t.connection.connected}</span>
          </Chip>
        );
      }
      const text = code === 503 ? t.connection.noMediamtx : fmt(t.connection.serverError, { code: code ?? "?" });
      return (
        <Chip size="sm" color="warning" variant="soft">
          <Wifi size={14} aria-hidden />
          <span title={code === 503 ? t.connection.noMediamtxHint : undefined}>{network ? `${network} · ${text}` : text}</span>
        </Chip>
      );
    }
    case "auth-error":
      return (
        <Chip size="sm" color="warning" variant="soft">
          <WifiOff size={14} aria-hidden />
          {t.connection.authError}
        </Chip>
      );
    case "offline":
      return (
        <Chip size="sm" color="danger" variant="soft">
          <WifiOff size={14} aria-hidden />
          {t.connection.offline}
        </Chip>
      );
    default:
      return (
        <Chip size="sm" variant="soft">
          <Spinner size="sm" />
          {t.connection.resolving}
        </Chip>
      );
  }
}
