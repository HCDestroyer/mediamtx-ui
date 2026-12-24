import { Card } from "@heroui/react";
import { ArrowRight, KeyRound } from "lucide-react";
import { t } from "../../i18n/es";
import { hrefFor } from "../../router";

const T = t.licenses.link;

/** Where a product's settings used to have its license: it is with the others now. */
export function LicenseLink() {
  return (
    <Card className="max-w-2xl" data-testid="license-link">
      <Card.Content className="flex flex-row flex-wrap items-center gap-3">
        <KeyRound size={18} aria-hidden className="shrink-0 text-[var(--muted)]" />
        <span className="flex min-w-0 flex-1 basis-60 flex-col">
          <span className="text-sm font-semibold">{T.title}</span>
          <span className="text-xs text-[var(--muted)]">{T.text}</span>
        </span>
        <a href={hrefFor({ name: "licenses" })} className="inline-flex items-center gap-1 text-sm font-semibold underline">{T.go} <ArrowRight size={14} aria-hidden /></a>
      </Card.Content>
    </Card>
  );
}
