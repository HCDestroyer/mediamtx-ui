// Renders the pictures of Nodo Radio Cabina's installer (24-bit BMP, what NSIS takes) into brand/nodo-radio/app:
// installer-side.bmp (the last page's side) and installer-header.bmp (the top of the others). Needs playwright.
const { chromium } = require("playwright");
const fs = require("node:fs");
const path = require("node:path");

const ROOT = path.join(__dirname, "..", "..", "brand", "nodo-radio");
const svg = (n) => `data:image/svg+xml;base64,${fs.readFileSync(path.join(ROOT, "svg", `nodo-radio-${n}.svg`)).toString("base64")}`;

// bmp writes RGBA rows (top first) as an uncompressed 24-bit BMP (bottom first, BGR, rows padded to 4 bytes).
function bmp(w, h, rgba) {
  const stride = (w * 3 + 3) & ~3;
  const out = Buffer.alloc(54 + stride * h);
  out.write("BM", 0, "latin1");
  out.writeUInt32LE(out.length, 2);
  out.writeUInt32LE(54, 10);
  out.writeUInt32LE(40, 14);
  out.writeInt32LE(w, 18);
  out.writeInt32LE(h, 22);
  out.writeUInt16LE(1, 26);
  out.writeUInt16LE(24, 28);
  out.writeUInt32LE(stride * h, 34);
  for (let y = 0; y < h; y++) {
    for (let x = 0; x < w; x++) {
      const from = (y * w + x) * 4;
      const to = 54 + (h - 1 - y) * stride + x * 3;
      out[to] = rgba[from + 2];
      out[to + 1] = rgba[from + 1];
      out[to + 2] = rgba[from];
    }
  }
  return out;
}

(async () => {
  const browser = await chromium.launch();
  const page = await browser.newPage();
  // Twice NSIS's own sizes (164x314 and 150x57), which it scales to the screen's.
  const draw = async (w, h, ground, items, out) => {
    const px = await page.evaluate(async ([w, h, ground, items]) => {
      const c = Object.assign(document.createElement("canvas"), { width: w, height: h });
      const g = c.getContext("2d");
      g.fillStyle = ground;
      g.fillRect(0, 0, w, h);
      for (const [src, x, y, iw, ih, alpha] of items) {
        const i = new Image();
        i.src = src;
        await i.decode();
        g.globalAlpha = alpha;
        g.drawImage(i, x, y, iw, ih);
      }
      return Array.from(g.getImageData(0, 0, w, h).data);
    }, [w, h, ground, items]);
    fs.writeFileSync(path.join(ROOT, "app", out), bmp(w, h, px));
  };
  await draw(328, 628, "#0b0c0f", [[svg("glyph-on-dark"), 90, 370, 380, 380, 0.12], [svg("logo-vertical-dark"), 34, 90, 260, 220, 1]], "installer-side.bmp");
  await draw(300, 114, "#ffffff", [[svg("logo-horizontal-light"), 22, 24, 262, 66, 1]], "installer-header.bmp");
  await browser.close();
})();
