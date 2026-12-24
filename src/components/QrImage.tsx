import { useEffect, useState } from "react";

/** A QR on white, drawn here: what it says never leaves the page. */
export function QrImage({ text, label, testId }: { text: string; label: string; testId?: string }) {
  const [svg, setSvg] = useState("");
  useEffect(() => {
    let gone = false;
    void import("qrcode").then((q) => q.toString(text, { type: "svg", margin: 1, width: 208 })).then((s) => { if (!gone) setSvg(s); });
    return () => { gone = true; };
  }, [text]);
  return <div className="size-56 shrink-0 rounded-xl bg-white p-2" role="img" aria-label={label} data-testid={testId} dangerouslySetInnerHTML={{ __html: svg }} />;
}
