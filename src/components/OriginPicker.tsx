/**
 * The address a subscriber's lists and links are built with, when the server has more than one (a domain and an IP,
 * a public address behind a NAT and this server as the panel sees it). Chips that wrap, never scroll sideways.
 */
export function OriginPicker({ origins, value, onChange, label, help, className = "" }: {
  origins: string[];
  value: number;
  onChange: (i: number) => void;
  label: string;
  help?: string;
  className?: string;
}) {
  return (
    <section className={className} data-testid="origin-picker">
      <h3 className="px-1 text-sm font-semibold">{label}</h3>
      <div role="radiogroup" aria-label={label} className="flex flex-wrap gap-1.5">
        {origins.map((o, i) => (
          <button key={o} type="button" role="radio" aria-checked={value === i} onClick={() => onChange(i)}
            className={`min-w-0 max-w-full truncate rounded-xl border px-3 py-1.5 font-mono text-xs outline-none focus-visible:ring-2 focus-visible:ring-[var(--focus)] ${value === i
              ? "border-[var(--accent)] bg-[color-mix(in_oklab,var(--accent)_12%,var(--surface))] font-semibold" : "border-[var(--border)] bg-[var(--surface)] text-[var(--muted)]"}`}>
            {o}
          </button>
        ))}
      </div>
      {help ? <p className="px-1 text-xs text-[var(--muted)]">{help}</p> : null}
    </section>
  );
}
