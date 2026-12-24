import { useProduct } from "../store/agentInfo";
import { NodoMark } from "./NodoMark";
import { NodoRadioMark } from "./NodoRadioMark";

/** The mark of the product in use: Nodo, or Nodo Radio on its edition. */
export function ProductMark({ size }: { size: number }) {
  return useProduct() === "radio" ? <NodoRadioMark size={size} /> : <NodoMark size={size} />;
}

/** Its name, written as in its logo: «Radio» in the brand's lime (darker on a light ground, so it reads). */
export function ProductName() {
  return useProduct() === "radio" ? <>Nodo <span className="text-[var(--accent-soft-foreground)]">Radio</span></> : <>Nodo</>;
}
