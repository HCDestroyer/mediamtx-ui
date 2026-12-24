import mark from "../assets/brand/nodo-radio-mark.svg";

/** NodoRadioMark is the Nodo Radio mark: Pantallín as a radio on the lime square, the sibling of NodoMark. */
export function NodoRadioMark({ size = 32, className }: { size?: number; className?: string }) {
  return <img src={mark} width={size} height={size} alt="" aria-hidden className={`shrink-0 ${className ?? ""}`} draggable={false} />;
}
