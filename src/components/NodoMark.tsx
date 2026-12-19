import mark from "../assets/brand/nodo-mark.svg";

/**
 * NodoMark is the Nodo Play mark (Pantallín on the lime square), in its micro version: the brand manual asks for it
 * below 48 px, and the panel shows it at 32 to 44.
 */
export function NodoMark({ size = 32, className }: { size?: number; className?: string }) {
  return <img src={mark} width={size} height={size} alt="" aria-hidden className={`shrink-0 ${className ?? ""}`} draggable={false} />;
}
