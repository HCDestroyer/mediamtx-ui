import horizontal from "../assets/brand/nodo-radio-logo-horizontal-dark.svg";
import vertical from "../assets/brand/nodo-radio-logo-vertical-dark.svg";

/** NodoRadioLogo is the Nodo Radio logo with its name, for the brand's black ground (#0b0c0f, painted in the file). */
export function NodoRadioLogo({ stacked, className }: { stacked?: boolean; className?: string }) {
  return <img src={stacked ? vertical : horizontal} alt="Nodo Radio" className={className} draggable={false} />;
}
