// Exporta los SVG del kit a PNG. Uso: node export.js   (requiere @resvg/resvg-js; ruta en RESVG)
const fs = require('fs'), path = require('path');
const {Resvg} = require(process.env.RESVG || 'C:/Users/tcwif/AppData/Local/Temp/claude/s/232483657577/scratchpad/rs/node_modules/@resvg/resvg-js');
const base = path.join(__dirname, '..', 'public', 'nodo', 'brand');
const svgDir = path.join(base, 'svg'), pngDir = path.join(base, 'png');
fs.mkdirSync(pngDir, {recursive: true});
const render = (name, width, out) => {
  const svg = fs.readFileSync(path.join(svgDir, name + '.svg'), 'utf8');
  const r = new Resvg(svg, {fitTo: {mode: 'width', value: width}, font: {loadSystemFonts: false}});
  fs.writeFileSync(path.join(pngDir, out + '.png'), r.render().asPng());
};
const sizes = {
  'icono-app': [1024, 512, 192, 180, 120],
  'icono-app-claro': [512],
  'icono-micro': [64, 48, 32, 16],
  'icono-panel': [1024, 512, 192, 180, 120],
  'icono-panel-claro': [512],
  'icono-panel-micro': [64, 48, 32, 16],
  'icono-studio': [1024, 512, 192, 180, 120],
  'icono-studio-claro': [512],
  'icono-studio-micro': [64, 48, 32, 16],
  'studio-android-primer-plano': [432], 'studio-android-fondo': [432], 'studio-android-monocromo': [432], 'studio-cuadrado': [512, 1024],
  'play-android-primer-plano': [432], 'play-android-fondo': [432], 'play-android-monocromo': [432], 'play-cuadrado': [512, 1024],
  'avatar-circulo': [400, 128],
  'pantallin-plano': [1000, 400],
  'pantallin-plano-sobre-claro': [1000],
  'pantallin-3d': [1000, 400],
  'mono-negro': [512], 'mono-blanco': [512], 'mono-negro-micro': [64, 32], 'mono-blanco-micro': [64, 32],
  'wordmark-blanco': [1200, 400], 'wordmark-negro': [1200, 400],
  'marca-de-agua-blanca': [640], 'marca-de-agua-negra': [640],
  'inline-oscuro': [1000], 'inline-claro': [1000],
};
for (const t of ['dark', 'light', 'lime']) {
  sizes[`horizontal-${t}`] = [1520, 760]; sizes[`horizontal-${t}-sin-apellido`] = [1520, 380];
  sizes[`vertical-${t}`] = [1040, 520];
}
Object.assign(sizes, {'horizontal-transparente-blanco': [1520], 'horizontal-transparente-negro': [1520], 'vertical-transparente-blanco': [1040], 'vertical-transparente-negro': [1040]});
for (const t of ['dark', 'light', 'lime']) { sizes[`horizontal-${t}-panel`] = [1520]; sizes[`vertical-${t}-panel`] = [1040]; }
Object.assign(sizes, {'horizontal-transparente-blanco-panel': [1520], 'horizontal-transparente-negro-panel': [1520]});
for (const t of ['dark', 'light', 'lime']) { sizes[`horizontal-${t}-studio`] = [1520]; sizes[`vertical-${t}-studio`] = [1040]; }
Object.assign(sizes, {'horizontal-transparente-blanco-studio': [1520], 'horizontal-transparente-negro-studio': [1520]});
for (const w of ['play', 'panel', 'vivo', 'go', 'studio']) { sizes[`pastilla-${w}-lima`] = [460]; sizes[`pastilla-${w}-oscura`] = [460]; }
let n = 0;
for (const [name, ws] of Object.entries(sizes)) for (const w of ws) { render(name, w, `${name}-${w}`); n++; }
console.log(n, 'png');
