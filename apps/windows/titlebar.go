package main

// titleBar is the window's own title bar, put in every page of the window (the launcher, Nodo TV, the page shown when
// the server does not answer) in a shadow root, so neither the page's styles nor its remote-control focus touch it.
// Dragging it moves the window, a double click maximizes, and its buttons go full screen, minimize, maximize and
// close. Over a channel it hides when the mouse rests and comes back when the mouse moves; a page without a picture
// keeps it shown.
const titleBar = `(function () {
  if (window.top !== window) return;
  var mark = '<svg viewBox="0 0 120 120" aria-hidden="true"><rect width="120" height="120" rx="28" fill="#b8ff3d"/>' +
    '<g transform="translate(60 60) scale(.9) translate(-60 -60)"><rect x="12" y="24" width="96" height="72" rx="22" fill="#2b2d33"/>' +
    '<rect x="21" y="33" width="78" height="54" rx="15" fill="#0b0c0f"/><rect x="38" y="48" width="12" height="20" rx="6" fill="#b8ff3d"/>' +
    '<rect x="70" y="48" width="12" height="20" rx="6" fill="#b8ff3d"/><path d="M52 77Q60 84 68 77" fill="none" stroke="#b8ff3d" stroke-width="4.5" stroke-linecap="round"/></g></svg>';
  // The host's own box is set inline with !important: the page's styles reach the host element (a page may style any
  // element), and must not move or grow it. Its states are attributes of its own, never classes the page may use.
  var place = "all:initial!important;position:fixed!important;top:0!important;left:0!important;right:0!important;" +
    "height:38px!important;z-index:2147483647!important;display:block!important;margin:0!important;padding:0!important;" +
    "font:600 13px/38px 'Segoe UI Variable Text','Segoe UI',system-ui,sans-serif!important;color:#f2f4f7!important;" +
    "user-select:none!important;-webkit-user-select:none!important";
  var css = '' +
    '.bar{display:flex;align-items:stretch;height:38px;background:linear-gradient(rgba(11,12,15,.92),rgba(11,12,15,.55) 70%,rgba(11,12,15,0));' +
    'transition:opacity .2s ease,transform .2s ease}' +
    ':host([np-solid]) .bar{background:rgba(11,12,15,.96);box-shadow:0 1px 0 rgba(255,255,255,.06)}' +
    ':host([np-away]) .bar{opacity:0;transform:translateY(-100%);pointer-events:none}' +
    '.drag{flex:1;display:flex;align-items:center;gap:10px;padding-left:14px;min-width:0;cursor:default}' +
    '.drag svg{width:20px;height:20px;flex:none;border-radius:6px}' +
    '.name{white-space:nowrap;overflow:hidden;text-overflow:ellipsis}' +
    '.where{color:#aab1bd;font-weight:400;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}' +
    '.b{width:46px;flex:none;display:flex;align-items:center;justify-content:center;color:#f2f4f7;cursor:default;' +
    'font:10px/1 "Segoe Fluent Icons","Segoe MDL2 Assets";transition:background .12s}' +
    '.b:hover{background:rgba(255,255,255,.1)}.b:active{background:rgba(255,255,255,.16)}' +
    '.b.x:hover{background:#c42b1c}.b.x:active{background:#a62417}' +
    '@media (max-width:420px){.where{display:none}}';
  var root, host, timer = 0, state = "max";
  function hasPicture() { var v = document.querySelector("video"); return !!(v && v.currentSrc && !v.paused); }
  function show() {
    if (!host) return;
    host.removeAttribute("np-away");
    host.style.setProperty("pointer-events", "auto", "important");
    clearTimeout(timer);
    timer = setTimeout(rest, 2500);
  }
  function rest() {
    if (!host) return;
    if (host.matches(":hover") || !hasPicture()) { timer = setTimeout(rest, 2500); return; }
    host.setAttribute("np-away", "");
    host.style.setProperty("pointer-events", "none", "important");
  }
  function paint() {
    if (!host) return;
    host.toggleAttribute("np-solid", !hasPicture());
    var full = root.getElementById("full");
    full.textContent = state === "full" ? "\uE73F" : "\uE740";
    full.title = state === "full" ? "Salir de pantalla completa (F11)" : "Pantalla completa (F11)";
    var max = root.getElementById("max");
    max.textContent = state === "normal" ? "\uE922" : "\uE923";
    max.title = state === "normal" ? "Maximizar" : state === "full" ? "Salir de pantalla completa" : "Restaurar";
  }
  window.__nodoPlayFrame = function (s) { state = s; paint(); show(); };
  function build() {
    if (host || !document.body) return;
    host = document.createElement("nodo-play-titlebar");
    host.style.cssText = place;
    root = host.attachShadow({ mode: "closed" });
    // A built sheet, not a <style>: Nodo TV's page allows no inline styles (its Content-Security-Policy).
    var sheet = new CSSStyleSheet();
    sheet.replaceSync(css);
    root.adoptedStyleSheets = [sheet];
    root.innerHTML = "<div class='bar'><div class='drag' id='drag'>" + mark +
      "<span class='name'>Nodo Play</span><span class='where' id='where'></span></div>" +
      "<div class='b' id='full'></div><div class='b' id='min' title='Minimizar'>\uE921</div><div class='b' id='max'></div>" +
      "<div class='b x' id='close' title='Cerrar'>\uE8BB</div></div>";
    document.documentElement.appendChild(host);
    var drag = root.getElementById("drag");
    drag.addEventListener("mousedown", function (e) { if (e.button === 0 && e.detail === 1) window.nodoPlayDrag(); });
    drag.addEventListener("dblclick", function () { window.nodoPlayMaximize(); });
    root.getElementById("full").addEventListener("click", function () { window.nodoPlayFullscreen(); });
    root.getElementById("min").addEventListener("click", function () { window.nodoPlayMinimize(); });
    root.getElementById("max").addEventListener("click", function () { window.nodoPlayMaximize(); });
    root.getElementById("close").addEventListener("click", function () { window.nodoPlayClose(); });
    if (window.nodoPlayBase && location.hostname !== "nodo.localhost") {
      window.nodoPlayBase(location.origin).then(function (b) {
        if (b) root.getElementById("where").textContent = "· " + String(b).replace(/^https?:\/\//, "");
      }, function () {});
    }
    window.nodoPlayState().then(function (s) { state = s; paint(); }, function () { paint(); });
    document.addEventListener("mousemove", show, true);
    document.addEventListener("play", paint, true);
    document.addEventListener("pause", paint, true);
    document.addEventListener("emptied", paint, true);
    setInterval(paint, 3000);
    show();
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", build); else build();
})();`
