import { Component, useEffect, useState, type ErrorInfo, type ReactNode } from "react";
import { Button, Spinner } from "@heroui/react";
import { t } from "../i18n/es";

const T = t.crash;
const RELOADED_AT = "nodo.panel.reloadedAt";

/** isChunkError tells a page whose file is gone (the agent was updated or restarted with a new panel) from a bug. */
export function isChunkError(e: unknown): boolean {
  const msg = e instanceof Error ? `${e.name} ${e.message}` : String(e);
  return /dynamically imported module|Importing a module script failed|error loading dynamically|ChunkLoadError|Unable to preload CSS/i.test(msg);
}

/**
 * reloadOnce reloads the page to fetch the panel's new files, at most once a minute so a server that keeps failing
 * shows the error instead of reloading forever. It says whether it reloaded.
 */
export function reloadOnce(): boolean {
  const last = Number(sessionStorage.getItem(RELOADED_AT) || 0);
  if (Date.now() - last < 60_000) return false;
  sessionStorage.setItem(RELOADED_AT, String(Date.now()));
  window.location.reload();
  return true;
}

/** installChunkRecovery reloads when Vite cannot preload a page's files, before React ever sees the error. */
export function installChunkRecovery() {
  window.addEventListener("vite:preloadError", (ev) => {
    if (reloadOnce()) ev.preventDefault();
  });
}

interface Props { children: ReactNode; /** Shown inside the shell: the menu stays usable. */ inline?: boolean }
interface State { error: unknown }

/**
 * ErrorBoundary keeps a failing page from blanking the whole panel: it shows what happened and a way out
 * (retry the page, reload the panel), and reloads by itself once when the page's files changed under it.
 */
export class ErrorBoundary extends Component<Props, State> {
  state: State = { error: null };

  static getDerivedStateFromError(error: unknown): State {
    return { error };
  }

  componentDidCatch(error: unknown, info: ErrorInfo) {
    console.error("panel error", error, info.componentStack);
    if (isChunkError(error)) reloadOnce();
  }

  render() {
    const { error } = this.state;
    if (!error) return this.props.children;
    const chunk = isChunkError(error);
    const detail = error instanceof Error ? error.message : String(error);
    return (
      <div role="alert" className={`mx-auto flex max-w-lg flex-col items-center gap-3 px-6 text-center ${this.props.inline ? "py-20" : "min-h-dvh justify-center"}`} data-testid="panel-error">
        <h1 className="text-lg font-semibold">{chunk ? T.updatedTitle : T.title}</h1>
        <p className="text-sm text-[var(--muted)]">{chunk ? T.updatedText : T.text}</p>
        {!chunk && detail ? <code className="max-w-full break-words rounded bg-[var(--surface-secondary)] px-2 py-1 text-xs">{detail.slice(0, 300)}</code> : null}
        <div className="flex flex-wrap justify-center gap-2">
          {!chunk ? <Button variant="secondary" onPress={() => this.setState({ error: null })}>{T.retry}</Button> : null}
          <Button onPress={() => window.location.reload()}>{T.reload}</Button>
        </div>
      </div>
    );
  }
}

/** Loading is the spinner of a page on its way; when it takes long it says so and offers to reload. */
export function Loading() {
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    const id = setTimeout(() => setSlow(true), 8000);
    return () => clearTimeout(id);
  }, []);
  return (
    <div className="grid place-items-center gap-3 py-24 text-center">
      <Spinner />
      {slow ? (
        <>
          <p className="max-w-sm text-sm text-[var(--muted)]">{T.slow}</p>
          <Button size="sm" variant="secondary" onPress={() => window.location.reload()}>{T.reload}</Button>
        </>
      ) : null}
    </div>
  );
}
