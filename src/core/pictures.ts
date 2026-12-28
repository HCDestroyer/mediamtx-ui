/** Makes a picture fit where it goes before it is uploaded, so nobody has to edit it: its sides, its weight, its kind. */

export interface PictureLimits {
  maxBytes: number;
  /** Longest sides accepted; without them only the weight counts. */
  maxWidth?: number;
  maxHeight?: number;
  /** Kinds the server takes as they are; the others become PNG or JPEG. */
  types: readonly string[];
}

/** Two megabytes, the limit of the agent for every picture. */
export const PICTURE_BYTES = 2 << 20;

export type Attempt = { type: "image/png" | "image/jpeg"; width: number; height: number; quality?: number };

const QUALITIES = [0.92, 0.85, 0.76, 0.66];
const SMALLEST = 64;

/**
 * What to try, from the best to the lightest. A picture with transparency stays a PNG and can only get smaller; the
 * others go down in quality first, which is seen less.
 */
export function attempts(width: number, height: number, clear: boolean, limits: Pick<PictureLimits, "maxWidth" | "maxHeight">): Attempt[] {
  const fit = Math.min(1, (limits.maxWidth ?? Infinity) / width, (limits.maxHeight ?? Infinity) / height);
  const out: Attempt[] = [];
  for (let scale = fit; ; scale *= 0.8) {
    const w = Math.max(1, Math.round(width * scale));
    const h = Math.max(1, Math.round(height * scale));
    if (scale !== fit && Math.max(w, h) < SMALLEST) break;
    if (clear) out.push({ type: "image/png", width: w, height: h });
    else for (const quality of QUALITIES) out.push({ type: "image/jpeg", width: w, height: h, quality });
  }
  return out;
}

const toBlob = (canvas: HTMLCanvasElement, a: Attempt) => new Promise<Blob | null>((done) => canvas.toBlob(done, a.type, a.quality));

function hasClear(canvas: HTMLCanvasElement): boolean {
  const { data } = canvas.getContext("2d", { willReadFrequently: true })!.getImageData(0, 0, canvas.width, canvas.height);
  for (let i = 3; i < data.length; i += 4) if (data[i]! < 250) return true;
  return false;
}

function draw(picture: ImageBitmap, width: number, height: number, back?: string): HTMLCanvasElement {
  const canvas = document.createElement("canvas");
  canvas.width = width;
  canvas.height = height;
  const c = canvas.getContext("2d")!;
  if (back) {
    c.fillStyle = back;
    c.fillRect(0, 0, width, height);
  }
  c.imageSmoothingQuality = "high";
  c.drawImage(picture, 0, 0, width, height);
  return canvas;
}

/**
 * The same picture when it already fits, or one that does. Null when it cannot be done: a drawing (SVG) that is too
 * heavy, an animation (GIF) where those are taken, or a file this browser cannot read as a picture.
 */
export async function fitPicture(file: File, limits: PictureLimits): Promise<File | null> {
  const light = file.size <= limits.maxBytes;
  const known = limits.types.includes(file.type);
  const sides = Boolean(limits.maxWidth || limits.maxHeight);
  if (light && known && !sides) return file;
  // Drawn again, a drawing would lose its lines and an animation would stand still.
  if (file.type === "image/svg+xml" || (file.type === "image/gif" && known)) return light && known ? file : null;
  let picture: ImageBitmap;
  try {
    picture = await createImageBitmap(file);
  } catch {
    return null;
  }
  try {
    const { width, height } = picture;
    if (light && known && width <= (limits.maxWidth ?? Infinity) && height <= (limits.maxHeight ?? Infinity)) return file;
    const small = Math.min(1, 400 / Math.max(width, height)); // enough to see whether something shows through
    const clear = file.type !== "image/jpeg" && hasClear(draw(picture, Math.max(1, Math.round(width * small)), Math.max(1, Math.round(height * small))));
    for (const a of attempts(width, height, clear, limits)) {
      const blob = await toBlob(draw(picture, a.width, a.height, clear ? undefined : "#fff"), a);
      if (blob && blob.type === a.type && blob.size <= limits.maxBytes) {
        const name = file.name.replace(/\.[^.]*$/, "") || "imagen";
        return new File([blob], `${name}.${a.type === "image/png" ? "png" : "jpg"}`, { type: a.type });
      }
    }
    return null;
  } finally {
    picture.close();
  }
}
