// Renders the Nodo Radio logo set (PNG, ICO, Android launcher resources) from brand/nodo-radio/svg.
// Run scripts/brand/radio_logo.py first when the vector sources change. Needs playwright and ImageMagick (convert).
const { chromium } = require("playwright");
const { execFileSync } = require("node:child_process");
const fs = require("node:fs");
const path = require("node:path");

const ROOT = path.join(__dirname, "..", "..", "brand", "nodo-radio");
const SVG = (n) => path.join(ROOT, "svg", `nodo-radio-${n}.svg`);
const INK = "#0b0c0f";
const LIME = "#b8ff3d";

const dataUrl = (file) => `data:image/svg+xml;base64,${fs.readFileSync(file).toString("base64")}`;
const mkdir = (...p) => { const d = path.join(ROOT, ...p); fs.mkdirSync(d, { recursive: true }); return d; };

(async () => {
  const browser = await chromium.launch();
  const ctx = await browser.newContext({ deviceScaleFactor: 1 });
  const page = await ctx.newPage();

  // Renders an HTML snippet to a PNG of the given size; transparent unless the snippet paints a background.
  async function shot(html, w, h, out, opaque = false) {
    await page.setViewportSize({ width: w, height: h });
    await page.setContent(`<body style="margin:0;width:${w}px;height:${h}px;overflow:hidden;background:transparent">${html}</body>`);
    await page.evaluate(() => Promise.all(Array.from(document.images).map((i) => i.decode().catch(() => {}))));
    await page.screenshot({ path: out, omitBackground: !opaque });
  }
  const img = (name, w, h, extra = "") => `<img src="${dataUrl(SVG(name))}" width="${w}" height="${h}" style="display:block;${extra}">`;

  // Icons
  const png = mkdir("png");
  for (const s of [16, 24, 32, 48, 64, 96, 128, 152, 167, 180, 192, 256, 384, 512, 1024]) {
    await shot(img("mark", s, s), s, s, path.join(png, `icon-${s}.png`));
  }
  for (const s of [192, 512]) {
    await shot(`<div style="width:${s}px;height:${s}px;border-radius:50%;overflow:hidden">${img("maskable", s, s)}</div>`, s, s, path.join(png, `icon-round-${s}.png`));
  }
  for (const s of [192, 512]) await shot(img("maskable", s, s), s, s, path.join(png, `icon-maskable-${s}.png`), true);
  await shot(img("mono-black", 512, 512), 512, 512, path.join(png, "mono-black-512.png"));
  await shot(img("mono-white", 512, 512), 512, 512, path.join(png, "mono-white-512.png"));
  await shot(img("glyph-on-dark", 512, 512), 512, 512, path.join(png, "glyph-on-dark-512.png"));
  await shot(img("glyph-on-light", 512, 512), 512, 512, path.join(png, "glyph-on-light-512.png"));

  // Logos with the name (the SVG viewBox keeps the ratio; render at four times for sharp edges on any screen).
  for (const v of ["horizontal-dark", "horizontal-light", "vertical-dark", "vertical-light"]) {
    const file = fs.readFileSync(SVG(`logo-${v}`), "utf8");
    const [, w, h] = file.match(/width="(\d+)" height="(\d+)"/).map(Number);
    await shot(img(`logo-${v}`, w * 4, h * 4), w * 4, h * 4, path.join(png, `logo-${v}.png`), v.endsWith("dark"));
  }

  // Backgrounds: splash screens, a wallpaper and the social card.
  const bg = mkdir("backgrounds");
  const vertical = (w) => `<img src="${dataUrl(SVG("logo-vertical-dark"))}" style="width:${w}px;display:block">`;
  const horizontal = (w) => `<img src="${dataUrl(SVG("logo-horizontal-dark"))}" style="width:${w}px;display:block">`;
  const center = (inner, w, h) => `<div style="width:${w}px;height:${h}px;background:${INK};display:flex;align-items:center;justify-content:center">${inner}</div>`;
  await shot(center(vertical(620), 1080, 1920), 1080, 1920, path.join(bg, "splash-portrait-1080x1920.png"), true);
  await shot(center(vertical(560), 1920, 1080), 1920, 1080, path.join(bg, "splash-landscape-1920x1080.png"), true);
  await shot(center(horizontal(900), 1200, 630), 1200, 630, path.join(bg, "social-card-1200x630.png"), true);
  await shot(center(horizontal(560), 640, 360), 640, 360, path.join(bg, "banner-tv-640x360.png"), true);
  await shot(`<div style="width:1920px;height:1080px;background:${INK};position:relative;overflow:hidden">${img("glyph-on-dark", 1100, 1100, "position:absolute;right:-180px;bottom:-260px;opacity:.07")}<div style="position:absolute;left:120px;top:120px">${img("mark", 120, 120)}</div></div>`, 1920, 1080, path.join(bg, "wallpaper-dark-1920x1080.png"), true);
  await shot(`<div style="width:1920px;height:1080px;background:${LIME};position:relative;overflow:hidden">${img("mono-black", 1100, 1100, "position:absolute;right:-180px;bottom:-260px;opacity:.10")}</div>`, 1920, 1080, path.join(bg, "wallpaper-lime-1920x1080.png"), true);

  // Android launcher resources, ready to copy into a res/ folder.
  const res = mkdir("android", "res");
  const dens = { mdpi: 1, hdpi: 1.5, xhdpi: 2, xxhdpi: 3, xxxhdpi: 4 };
  for (const [d, k] of Object.entries(dens)) {
    const dir = path.join(res, `mipmap-${d}`);
    fs.mkdirSync(dir, { recursive: true });
    const s = Math.round(48 * k);
    const f = Math.round(108 * k);
    await shot(img("mark", s, s), s, s, path.join(dir, "ic_launcher.png"));
    await shot(`<div style="width:${s}px;height:${s}px;border-radius:50%;overflow:hidden">${img("maskable", s, s)}</div>`, s, s, path.join(dir, "ic_launcher_round.png"));
    await shot(img("adaptive-foreground", f, f), f, f, path.join(dir, "ic_launcher_foreground.png"));
  }
  fs.mkdirSync(path.join(res, "mipmap-anydpi-v26"), { recursive: true });
  const adaptive = (name) => `<?xml version="1.0" encoding="utf-8"?>\n<adaptive-icon xmlns:android="http://schemas.android.com/apk/res/android">\n    <background android:drawable="@color/ic_launcher_background"/>\n    <foreground android:drawable="@mipmap/ic_launcher_foreground"/>\n</adaptive-icon>\n`;
  fs.writeFileSync(path.join(res, "mipmap-anydpi-v26", "ic_launcher.xml"), adaptive());
  fs.writeFileSync(path.join(res, "mipmap-anydpi-v26", "ic_launcher_round.xml"), adaptive());
  fs.mkdirSync(path.join(res, "values"), { recursive: true });
  fs.writeFileSync(path.join(res, "values", "ic_launcher_background.xml"), `<?xml version="1.0" encoding="utf-8"?>\n<resources>\n    <color name="ic_launcher_background">${LIME}</color>\n</resources>\n`);

  await browser.close();

  // Windows icon (the booth's program) and the web favicons.
  const app = mkdir("app");
  const sizes = [16, 24, 32, 48, 64, 128, 256].map((s) => path.join(png, `icon-${s}.png`));
  execFileSync("convert", [...sizes, path.join(app, "nodo-radio.ico")]);
  execFileSync("convert", [path.join(png, "icon-16.png"), path.join(png, "icon-32.png"), path.join(png, "icon-48.png"), path.join(app, "favicon.ico")]);
  fs.copyFileSync(path.join(png, "icon-180.png"), path.join(app, "apple-touch-icon.png"));
  fs.copyFileSync(SVG("mark"), path.join(app, "favicon.svg"));
  console.log("done");
})();
