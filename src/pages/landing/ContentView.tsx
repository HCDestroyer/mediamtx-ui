import { useCallback, useState, type ReactNode } from "react";
import { Button, toast, useOverlayState } from "@heroui/react";
import { buttonVariants } from "@heroui/styles";
import { ExternalLink, RotateCcw, Save, Undo2 } from "lucide-react";
import { isHexColor, same, type LandingApi } from "../../core/agent/landing";
import type { LandingContent, SectionKey } from "../../core/landing/types";
import { ErrorView, LoadingView, problemOf } from "../../components/StateViews";
import { SwitchField } from "../../components/SwitchField";
import { Confirm, Fold, NumberText, StringList, T, Text, TitleFields, errorText, useLeaveGuard, useLoad } from "./common";
import { AccentField, CardsSection, Counted, FaqList, LinksList, LogoPicker } from "./contentParts";

const C = T.content;
const G = C.groups;

/** The save bar of an editor: it stays under the header while the long form scrolls. */
export function SaveBar({ dirty, busy, canSave, onSave, onDiscard, children }: {
  dirty: boolean; busy: boolean; canSave: boolean; onSave: () => void; onDiscard: () => void; children?: ReactNode;
}) {
  return (
    <div className="sticky top-[calc(var(--sticky-top)+0.5rem)] z-20 flex min-w-0 flex-wrap items-center gap-2 rounded-2xl border border-[var(--border)] bg-[color-mix(in_oklab,var(--surface)_88%,transparent)] p-3 shadow-[0_8px_24px_-16px_rgba(0,0,0,0.5)] backdrop-blur-md"
      data-testid="landing-savebar">
      <Button variant="primary" isPending={busy} isDisabled={!dirty || !canSave} onPress={onSave} data-testid="landing-save"><Save size={16} aria-hidden /> {T.save}</Button>
      {dirty ? <Button variant="ghost" onPress={onDiscard}><Undo2 size={16} aria-hidden /> {T.discard}</Button> : null}
      <span className={`mr-auto text-sm ${dirty ? "font-medium text-[var(--warning)]" : "text-[var(--muted)]"}`} role="status">{dirty ? T.unsaved : T.upToDate}</span>
      {children}
    </div>
  );
}

/** The page's texts, sections, logo and color: one form, saved at once. */
export function ContentView({ api }: { api: LandingApi }) {
  const { data, error, reload } = useLoad(useCallback(() => api.content(), [api]));
  const media = useLoad(useCallback(() => api.media(), [api]));
  const [saved, setSaved] = useState<LandingContent | null>(null);
  const [draft, setDraft] = useState<LandingContent | null>(null);
  const [busy, setBusy] = useState(false);
  const reset = useOverlayState();
  const base = saved ?? data;
  const v = draft ?? base;
  const dirty = Boolean(draft && base && !same(draft, base));
  useLeaveGuard(dirty);
  if (error && !data) return <ErrorView title={T.failed} problem={problemOf(error)} onRetry={reload} />;
  if (!v) return <LoadingView label={T.loading} rows={6} />;

  const set = <K extends keyof LandingContent>(key: K, value: LandingContent[K]) => setDraft({ ...v, [key]: value });
  const shown = (k: SectionKey) => v.sections[k] !== false;
  const show = (k: SectionKey) => (
    <SwitchField label={C.show} isSelected={shown(k)} onChange={(on) => set("sections", { ...v.sections, [k]: on })} />
  );
  const save = async () => {
    setBusy(true);
    try {
      const next = await api.saveContent(v);
      setSaved(next ?? v);
      setDraft(null);
      toast.success(T.saved);
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    } finally {
      setBusy(false);
    }
  };
  const restore = async () => {
    try {
      await api.reset("content");
      setSaved(await api.content());
      setDraft(null);
      toast.success(C.resetDone);
    } catch (e) {
      toast.danger(T.failed, { description: errorText(e) });
    }
  };

  return (
    <section className="flex min-w-0 flex-col gap-4">
      <SaveBar dirty={dirty} busy={busy} canSave={isHexColor(v.brand.accent)} onSave={() => void save()} onDiscard={() => setDraft(null)}>
        <a href={api.siteUrl} target="_blank" rel="noreferrer" className={`${buttonVariants({ variant: "secondary", size: "sm" })} inline-flex items-center gap-1.5`} data-testid="landing-view-site">
          <ExternalLink size={15} aria-hidden /> {T.viewSite}
        </a>
        <Button size="sm" variant="ghost" onPress={reset.open} className="text-[var(--danger)]"><RotateCcw size={15} aria-hidden /> {C.reset}</Button>
      </SaveBar>

      <Fold title={G.brand.title} hint={G.brand.hint} defaultOpen testId="landing-fold-brand">
        <div className="grid min-w-0 gap-4 md:grid-cols-2">
          <Text label={C.brand.name} value={v.brand.name} onChange={(name) => set("brand", { ...v.brand, name })} testId="landing-brand-name" />
          <Text label={C.brand.tagline} value={v.brand.tagline} onChange={(tagline) => set("brand", { ...v.brand, tagline })} />
        </div>
        <LogoPicker api={api} value={v.brand.logo} onChange={(logo) => set("brand", { ...v.brand, logo })} media={media.data ?? []} onUploaded={media.reload} />
        <AccentField value={v.brand.accent} onChange={(accent) => set("brand", { ...v.brand, accent })} />
        <Counted label={C.brand.seoTitle} value={v.seo.title} onChange={(title) => set("seo", { ...v.seo, title })} help={C.brand.seoTitleHelp} />
        <Counted label={C.brand.seoDescription} value={v.seo.description} onChange={(description) => set("seo", { ...v.seo, description })} help={C.brand.seoDescriptionHelp} rows={3} />
      </Fold>

      <Fold title={G.hero.title} hint={G.hero.hint}>
        <Text label={C.hero.eyebrow} value={v.hero.eyebrow} onChange={(eyebrow) => set("hero", { ...v.hero, eyebrow })} />
        <div className="grid min-w-0 gap-4 md:grid-cols-2">
          <Text label={C.hero.title} value={v.hero.title} onChange={(title) => set("hero", { ...v.hero, title })} />
          <Text label={C.hero.highlight} value={v.hero.highlight} onChange={(highlight) => set("hero", { ...v.hero, highlight })} />
        </div>
        <Text label={C.hero.subtitle} value={v.hero.subtitle} onChange={(subtitle) => set("hero", { ...v.hero, subtitle })} rows={3} />
        <div className="grid min-w-0 gap-4 md:grid-cols-2">
          <Text label={C.hero.primaryCta} value={v.hero.primaryCta} onChange={(primaryCta) => set("hero", { ...v.hero, primaryCta })} />
          <Text label={C.hero.secondaryCta} value={v.hero.secondaryCta} onChange={(secondaryCta) => set("hero", { ...v.hero, secondaryCta })} />
        </div>
      </Fold>

      <Fold title={G.sectors.title} hint={G.sectors.hint} hidden={!shown("sectors")}>
        {show("sectors")}
        <StringList label={G.sectors.title} items={v.sectors} onChange={(s) => set("sectors", s)} addLabel={C.sectors.add} itemLabel={C.sectors.item} />
      </Fold>

      <Fold title={G.solutions.title} hint={G.solutions.hint} hidden={!shown("solutions")}>
        {show("solutions")}
        <CardsSection value={v.solutions} onChange={(s) => set("solutions", s)} points testId="landing-solutions" />
      </Fold>

      <Fold title={G.apps.title} hint={G.apps.hint} hidden={!shown("apps")}>
        {show("apps")}
        <CardsSection value={v.apps} onChange={(s) => set("apps", s)} />
      </Fold>

      <Fold title={G.steps.title} hint={G.steps.hint} hidden={!shown("steps")}>
        {show("steps")}
        <CardsSection value={v.steps} onChange={(s) => set("steps", s)} />
      </Fold>

      <Fold title={G.features.title} hint={G.features.hint} hidden={!shown("features")}>
        {show("features")}
        <CardsSection value={v.features} onChange={(s) => set("features", s)} />
      </Fold>

      <Fold title={G.radio.title} hint={G.radio.hint} hidden={!shown("radio")}>
        {show("radio")}
        <TitleFields value={v.radio} onChange={(x) => set("radio", { ...v.radio, ...x })} />
        <StringList label={C.points} items={v.radio.points} onChange={(points) => set("radio", { ...v.radio, points })} addLabel={C.addPoint} itemLabel={C.point} />
      </Fold>

      <Fold title={G.panel.title} hint={G.panel.hint} hidden={!shown("panel")}>
        {show("panel")}
        <TitleFields value={v.panel} onChange={(x) => set("panel", { ...v.panel, ...x })} />
        <StringList label={C.points} items={v.panel.points} onChange={(points) => set("panel", { ...v.panel, points })} addLabel={C.addPoint} itemLabel={C.point} />
      </Fold>

      <Fold title={G.downloads.title} hint={G.downloads.hint} hidden={!shown("downloads")}>
        {show("downloads")}
        <TitleFields value={v.downloads} onChange={(downloads) => set("downloads", downloads)} />
      </Fold>

      <Fold title={G.pricing.title} hint={G.pricing.hint} hidden={!shown("pricing")}>
        {show("pricing")}
        <TitleFields value={v.pricing} onChange={(x) => set("pricing", { ...v.pricing, ...x })} />
        <div className="grid min-w-0 gap-4 md:grid-cols-2">
          <Text label={C.pricing.currency} value={v.pricing.currency} onChange={(currency) => set("pricing", { ...v.pricing, currency: currency.slice(0, 6) })} help={C.pricing.currencyHelp} />
          <NumberText label={C.pricing.yearlyDiscount} value={v.pricing.yearlyDiscount} onChange={(n) => set("pricing", { ...v.pricing, yearlyDiscount: Math.min(n, 90) })}
            help={C.pricing.yearlyDiscountHelp} />
        </div>
        <Text label={C.pricing.note} value={v.pricing.note} onChange={(note) => set("pricing", { ...v.pricing, note })} rows={2} />
      </Fold>

      <Fold title={G.faq.title} hint={G.faq.hint} hidden={!shown("faq")}>
        {show("faq")}
        <Text label={C.sectionTitle} value={v.faq.title} onChange={(title) => set("faq", { ...v.faq, title })} />
        <FaqList items={v.faq.items} onChange={(items) => set("faq", { ...v.faq, items })} />
      </Fold>

      <Fold title={G.contact.title} hint={G.contact.hint} hidden={!shown("contact")}>
        {show("contact")}
        <TitleFields value={v.contact} onChange={(x) => set("contact", { ...v.contact, ...x })} />
        <div className="grid min-w-0 gap-4 md:grid-cols-2">
          <Text label={C.contact.email} value={v.contact.email} onChange={(email) => set("contact", { ...v.contact, email })} mode="email" type="email" />
          <Text label={C.contact.phone} value={v.contact.phone} onChange={(phone) => set("contact", { ...v.contact, phone })} mode="tel" type="tel" />
          <Text label={C.contact.whatsapp} value={v.contact.whatsapp} onChange={(whatsapp) => set("contact", { ...v.contact, whatsapp })} mode="tel" type="tel"
            help={C.contact.whatsappHelp} />
          <Text label={C.contact.address} value={v.contact.address} onChange={(address) => set("contact", { ...v.contact, address })} />
          <Text label={C.contact.hours} value={v.contact.hours} onChange={(hours) => set("contact", { ...v.contact, hours })} />
        </div>
      </Fold>

      <Fold title={G.footer.title} hint={G.footer.hint}>
        <Text label={C.footer.text} value={v.footer.text} onChange={(text) => set("footer", { ...v.footer, text })} rows={2} />
        <span className="text-sm font-medium">{C.footer.links}</span>
        <LinksList items={v.footer.links} onChange={(links) => set("footer", { ...v.footer, links })} />
      </Fold>

      <Confirm state={reset} danger title={C.resetTitle} body={C.resetText} action={C.reset} onConfirm={() => void restore()} />
    </section>
  );
}
