import { useEffect, useState } from "react";

/** A QR on white, drawn here: what it says never leaves the page. large: for a long text, whose squares are small. */
export function QrImage({ text, label, testId, large }: { text: string; label: string; testId?: string; large?: boolean }) {
  const [svg, setSvg] = useState("");
  useEffect(() => {
    let gone = false;
    void import("qrcode").then((q) => q.toString(text, { type: "svg", margin: 1, width: large ? 272 : 208 })).then((s) => { if (!gone) setSvg(s); });
    return () => { gone = true; };
  }, [text, large]);
  return <div className={`${large ? "size-72" : "size-56"} max-w-full shrink-0 rounded-xl bg-white p-2 [&_svg]:h-auto [&_svg]:max-w-full`} role="img" aria-label={label} data-testid={testId} dangerouslySetInnerHTML={{ __html: svg }} />;
}
