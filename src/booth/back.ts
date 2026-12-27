/** What the last press of Back tried to close: the window on top, and how many layers (windows, open lists) there were. */
export interface Tried<L> { top: L; layers: number }

/** What Back closes now, from the layers open, the last one on top; null when nothing is open, or when what the last
 * press tried to close is still there just the same: a window that does not close must not hold the person. */
export function backCloses<L>(layers: L[], tried: Tried<L> | null): Tried<L> | null {
  const top = layers[layers.length - 1];
  if (top === undefined || (tried && tried.top === top && tried.layers === layers.length)) return null;
  return { top, layers: layers.length };
}
