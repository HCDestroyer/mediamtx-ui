import { useEffect, useState } from "react";
import { Alert, Button, Card, FieldError, Input, Label, TextField, toast } from "@heroui/react";
import { AgentError, type AgentClient } from "../core/agent/api";
import { SLATE_AFTER_MAX, SLATE_AFTER_MIN, SLATE_TEXT_MAX } from "../core/agent/form";
import type { SlateState } from "../core/agent/types";
import { fmt, t } from "../i18n/es";
import { SlateBackgroundPicker, SlatePreview, type SlateChoice } from "./SlateBackgroundPicker";
import { SlatePicture } from "./SlatePicture";
import { SwitchField } from "./SwitchField";

/** The agent-wide waiting screen: off until switched on; channels that follow the agent's settings use it. */
export function SlateCard({ client, canEdit }: { client: AgentClient; canEdit: boolean }) {
  const [state, setState] = useState<SlateState | null>(null);
  const [enabled, setEnabled] = useState(false);
  const [text, setText] = useState("");
  const [after, setAfter] = useState("");
  const [image, setImage] = useState("");
  const [hideText, setHideText] = useState(false);
  const [background, setBackground] = useState<SlateChoice>("dark");
  const [saving, setSaving] = useState(false);

  const load = (s: SlateState) => {
    setState(s);
    setEnabled(s.default.enabled);
    setText(s.default.text ?? "");
    setAfter(s.default.afterSec ? String(s.default.afterSec) : "");
    setImage(s.default.image ?? "");
    setHideText(!!(s.default.image && s.default.hideText));
    setBackground(s.default.image ? "image" : (s.default.background ?? "dark"));
  };
  useEffect(() => {
    let live = true;
    client.slate().then((s) => live && load(s), () => undefined);
    return () => {
      live = false;
    };
  }, [client]);

  if (!state) return null;
  const afterNum = Number(after);
  // The control characters are what the check is for: a slate text may not hold them.
  // oxlint-disable-next-line no-control-regex
  const textBad = [...text].length > SLATE_TEXT_MAX || /[\u0000-\u001f\u007f]/.test(text);
  const imageMissing = background === "image" && !image;
  const afterBad = after.trim() !== "" && !(/^\d+$/.test(after.trim()) && afterNum >= SLATE_AFTER_MIN && afterNum <= SLATE_AFTER_MAX);

  const save = async () => {
    setSaving(true);
    try {
      load(
        await client.slateSave({
          enabled,
          ...(text.trim() ? { text: text.trim() } : {}),
          ...(background === "image" ? { image, ...(hideText ? { hideText: true } : {}) } : { background: background || "dark" }),
          ...(after.trim() ? { afterSec: afterNum } : {}),
        }),
      );
      toast.success(t.slate.saved);
    } catch (e) {
      toast.danger((e instanceof AgentError && e.detail) || t.slate.saveFailed);
    } finally {
      setSaving(false);
    }
  };

  return (
    <Card data-testid="slate-card">
      <Card.Header>
        <Card.Title>{t.slate.title}</Card.Title>
      </Card.Header>
      <Card.Content className="flex flex-col gap-4">
        <p className="text-sm text-[var(--muted)]">{t.slate.help}</p>
        {!state.available ? (
          <Alert status="warning">
            <Alert.Content>
              <Alert.Description>{fmt(t.slate.unavailable, { error: state.error ?? "" })}</Alert.Description>
            </Alert.Content>
          </Alert>
        ) : null}
        <SwitchField label={t.slate.enabled} help={t.slate.enabledHelp} isSelected={enabled} onChange={setEnabled} isDisabled={!canEdit} />
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <TextField value={text} onChange={setText} isInvalid={textBad} isDisabled={!canEdit}>
            <Label>{t.slate.text}</Label>
            <Input placeholder={t.slate.textPlaceholder} maxLength={SLATE_TEXT_MAX} />
            <FieldError>{t.slate.errors.text}</FieldError>
            <p className="text-xs text-[var(--muted)]">{t.slate.textHelp}</p>
          </TextField>
          <TextField value={after} onChange={setAfter} isInvalid={afterBad} isDisabled={!canEdit}>
            <Label>{t.slate.after}</Label>
            <Input inputMode="numeric" placeholder="10" />
            <FieldError>{t.slate.errors.after}</FieldError>
          </TextField>
        </div>
        <p className="-mt-2 text-xs text-[var(--muted)]">{t.slate.afterHelp}</p>
        <SlateBackgroundPicker value={background} onChange={setBackground} isDisabled={!canEdit} />
        {background === "image" ? (
          <>
            <SlatePicture client={client} value={image} onChange={setImage} isDisabled={!canEdit} />
            {image ? (
              <>
                <SwitchField label={t.slate.showText} help={t.slate.showTextHelp} isSelected={!hideText} onChange={(show) => setHideText(!show)} isDisabled={!canEdit} />
                <SlatePreview client={client} title={t.slate.previewChannel} text={text.trim()} background="" image={image} hideText={hideText} />
              </>
            ) : null}
          </>
        ) : (
          <SlatePreview client={client} title={t.slate.previewChannel} text={text.trim()} background={background} />
        )}
        {canEdit ? (
          <div>
            <Button onPress={() => void save()} isPending={saving} isDisabled={textBad || afterBad || imageMissing}>
              {t.slate.save}
            </Button>
          </div>
        ) : (
          <p className="text-xs text-[var(--muted)]">{t.slate.adminOnly}</p>
        )}
      </Card.Content>
    </Card>
  );
}
