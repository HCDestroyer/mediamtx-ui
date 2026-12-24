package main

// pageLog sends the page's errors to cabina.log: the window has no developer tools, and a page that fails to start
// otherwise leaves only an empty window.
const pageLog = `(function () {
  function send(kind, msg) { try { window.cabinaLog(kind + ": " + String(msg).slice(0, 2000)); } catch (e) {} }
  window.addEventListener("error", function (e) { send("error", (e.message || e) + " " + (e.filename || "") + ":" + (e.lineno || "")); });
  window.addEventListener("unhandledrejection", function (e) { send("rejection", e.reason && (e.reason.stack || e.reason)); });
})();`

// titleBar is the window's own title bar, the same as Nodo Play's for Windows (apps/windows/titlebar.go) with the
// Nodo Radio mark (brand/nodo-radio): put in the page in a shadow root, so the page's styles do not touch it.
// Dragging it moves the window, a double click maximizes, and its buttons minimize, maximize and close. The page
// leaves it room through the --titlebar variable.
const titleBar = `(function () {
  if (window.top !== window) return;
  var H = 38;
  var mark = '<svg viewBox="0 0 120 120" aria-hidden="true"><rect width="120" height="120" rx="28" fill="#b8ff3d"/><g transf' +
    'orm="translate(60 62) scale(.9) translate(-60 -62)"><path d="M82 38 98 14" fill="none" stroke="#2b2d33" stroke' +
    '-width="5" stroke-linecap="round"/><circle cx="99" cy="13" r="5.5" fill="#2b2d33"/><rect x="10" y="38" width="' +
    '100" height="62" rx="20" fill="#2b2d33"/><rect x="18" y="46" width="58" height="46" rx="14" fill="#0b0c0f"/><r' +
    'ect x="31" y="58" width="10" height="17" rx="5" fill="#b8ff3d"/><rect x="53" y="58" width="10" height="17" rx=' +
    '"5" fill="#b8ff3d"/><path d="M38 82Q47 89 56 82" fill="none" stroke="#b8ff3d" stroke-width="4" stroke-linecap=' +
    '"round"/><circle cx="93" cy="62" r="9" fill="#0b0c0f"/><path d="M93 62 98 56" stroke="#b8ff3d" stroke-width="3' +
    '" stroke-linecap="round"/><g fill="#b8ff3d"><circle cx="86" cy="80" r="2.6"/><circle cx="94" cy="80" r="2.6"/>' +
    '<circle cx="102" cy="80" r="2.6"/><circle cx="90" cy="87" r="2.6"/><circle cx="98" cy="87" r="2.6"/></g></g></' +
    'svg>';
  // The page itself never scrolls (its content does, under the bar), so right:0 is the window's right edge.
  var place = "all:initial!important;position:fixed!important;top:0!important;left:0!important;right:0!important;" +
    "height:" + H + "px!important;z-index:2147483647!important;display:block!important;margin:0!important;padding:0!important;" +
    "font:600 13px/" + H + "px 'Segoe UI Variable Text','Segoe UI',system-ui,sans-serif!important;color:#f2f4f7!important;" +
    "user-select:none!important;-webkit-user-select:none!important";
  var css = '' +
    '.bar{display:flex;align-items:stretch;height:' + H + 'px;background:rgba(11,12,15,.96);box-shadow:0 1px 0 rgba(255,255,255,.06)}' +
    '.drag{flex:1;display:flex;align-items:center;gap:10px;padding-left:14px;min-width:0;cursor:default}' +
    '.drag svg{width:20px;height:20px;flex:none;border-radius:6px}' +
    '.name{white-space:nowrap;overflow:hidden;text-overflow:ellipsis}' +
    '.b{width:46px;flex:none;display:flex;align-items:center;justify-content:center;color:#f2f4f7;cursor:default;' +
    'font:10px/1 "Segoe Fluent Icons","Segoe MDL2 Assets";transition:background .12s}' +
    '.b:hover{background:rgba(255,255,255,.1)}.b:active{background:rgba(255,255,255,.16)}' +
    '.b.x:hover{background:#c42b1c}.b.x:active{background:#a62417}';
  var root, host, state = "normal";
  function paint() {
    if (!host) return;
    var max = root.getElementById("max");
    max.textContent = state === "max" ? "\uE923" : "\uE922";
    max.title = state === "max" ? "Restaurar" : "Maximizar";
  }
  window.__cabinaFrame = function (s) { state = s; paint(); };
  function build() {
    if (host || !document.body) return;
    document.documentElement.style.setProperty("--titlebar", H + "px");
    host = document.createElement("nodo-cabina-titlebar");
    host.style.cssText = place;
    root = host.attachShadow({ mode: "closed" });
    var sheet = new CSSStyleSheet();
    sheet.replaceSync(css);
    root.adoptedStyleSheets = [sheet];
    root.innerHTML = "<div class='bar'><div class='drag' id='drag'>" + mark +
      "<span class='name'>Nodo Radio Cabina</span></div>" +
      "<div class='b' id='min' title='Minimizar'>\uE921</div><div class='b' id='max'></div>" +
      "<div class='b x' id='close' title='Cerrar'>\uE8BB</div></div>";
    document.documentElement.appendChild(host);
    var drag = root.getElementById("drag");
    drag.addEventListener("mousedown", function (e) { if (e.button === 0 && e.detail === 1) window.cabinaDrag(); });
    drag.addEventListener("dblclick", function () { window.cabinaMaximize(); });
    root.getElementById("min").addEventListener("click", function () { window.cabinaMinimize(); });
    root.getElementById("max").addEventListener("click", function () { window.cabinaMaximize(); });
    root.getElementById("close").addEventListener("click", function () { window.cabinaClose(); });
    window.cabinaState().then(function (s) { state = s; paint(); }, function () { paint(); });
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", build); else build();
})();`
