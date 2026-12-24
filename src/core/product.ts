export type Product = "nodo" | "radio";

/**
 * The product this panel presents itself as: that of the server in use, and until its edition is known, that of the
 * agent that serves the page (it marks index.html, agent/internal/web).
 */
export function productOf(edition: string | null, served: string | undefined): Product {
  return (edition ?? served) === "radio" ? "radio" : "nodo";
}

export const PRODUCT_NAME: Record<Product, string> = { nodo: "Nodo", radio: "Nodo Radio" };
