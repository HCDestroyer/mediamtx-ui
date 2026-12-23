// The launcher of the packaged TV app (LG webOS, Samsung Tizen). Its start follows the Android app: a saved server (or
// the one the package was made for) connects on its own; otherwise it asks for the provider's address, with the saved
// servers to pick from. Then it opens that server's Nodo TV. Plain ES5 so the oldest TV browsers run it.
(function () {
  "use strict";
  var KEY = "nodo.server";      // the server in use
  var LIST = "nodo.servers";    // the servers used on this TV, latest first
  var $ = function (id) { return document.getElementById(id); };
  var timer = 0;
  var confirmForget = "";

  // "10.0.0.1:8080", "nodo.ejemplo" or a full URL, to the base URL of the server.
  function normalize(s) {
    s = String(s || "").trim().replace(/\/+$/, "");
    if (!s) return "";
    if (!/^https?:\/\//i.test(s)) s = "http://" + s;
    if (!/^https?:\/\/[A-Za-z0-9.\-\[\]:]+$/.test(s)) return "";
    return s;
  }
  var shown = function (base) { return base.replace(/^https?:\/\//, ""); };

  function servers() {
    try {
      var l = JSON.parse(localStorage.getItem(LIST) || "[]");
      return Object.prototype.toString.call(l) === "[object Array]" ? l : [];
    } catch (e) { return []; }
  }
  function remember(base) {
    var l = [base];
    var old = servers();
    for (var i = 0; i < old.length && l.length < 8; i++) if (old[i] !== base) l.push(old[i]);
    localStorage.setItem(LIST, JSON.stringify(l));
    localStorage.setItem(KEY, base);
    keepInApp();
  }
  function forget(base) {
    var l = servers().filter(function (s) { return s !== base; });
    localStorage.setItem(LIST, JSON.stringify(l));
    if (localStorage.getItem(KEY) === base) localStorage.removeItem(KEY);
    keepInApp();
  }
  // Nodo Play for Windows keeps a copy of the list in its own folder (see below).
  function keepInApp() {
    if (app && typeof app.remember === "function") app.remember(servers(), localStorage.getItem(KEY) || "").then(null, function () {});
  }

  // Nodo Play for Windows puts window.nodoPlay in its pages: there the server opens through the app, which plays
  // every channel's audio with its own FFmpeg.
  var app = window.nodoPlay && typeof window.nodoPlay.server === "function" ? window.nodoPlay : null;
  var platform = app ? "windows" : window.tizen ? "tizen" : /Web0S|webOS/i.test(navigator.userAgent) ? "webos" : "tv";
  var MODE = "nodo.mode"; // "direct": the last time the app opened «Otro servidor»; otherwise a Nodo server
  var SERVICE = String(window.NODO_SERVICE_URL || "").replace(/\/+$/, "");

  // The launcher stays in the history: "Cambiar servidor" in Nodo TV comes back here.
  function open(base) {
    remember(base);
    localStorage.setItem(MODE, "nodo");
    sessionStorage.setItem("nodo.left", "1");
    if (app) {
      app.server(base).then(function (local) { location.href = local + "/tv/?app=windows"; },
        function () { ask("No se pudo abrir ese servidor desde la app."); });
      return;
    }
    location.href = base + "/tv/?app=" + platform;
  }

  // «Otro servidor»: the copy of Nodo TV inside the package, which asks the Nodo service for the servers.
  function openDirect() {
    localStorage.setItem("nodo.service", SERVICE);
    localStorage.setItem(MODE, "direct");
    sessionStorage.setItem("nodo.left", "1");
    location.href = "tv/index.html?app=" + platform + "&direct=1";
  }
  // The line «Otro servidor» saved on this TV, if any.
  function directLine() {
    try {
      var x = JSON.parse(localStorage.getItem("nodo.tv.xtream") || "null");
      return x && x.url && x.user && x.name ? x : null;
    } catch (e) { return null; }
  }
  function lastDirect() { return SERVICE && localStorage.getItem(MODE) === "direct" ? directLine() : null; }

  function starting(label, go) {
    $("ask").hidden = true;
    $("starting").hidden = false;
    $("server-name").textContent = label;
    document.addEventListener("keydown", change);
    timer = setTimeout(go, 2500);
  }
  function startNodo(base) { starting(shown(base), function () { open(base); }); }

  function change(ev) {
    ev.preventDefault();
    ask("");
  }

  function drawSaved() {
    var list = servers();
    var ul = $("saved-list");
    ul.innerHTML = "";
    $("saved").hidden = list.length === 0;
    var current = localStorage.getItem(KEY);
    list.forEach(function (base) {
      var li = document.createElement("li");
      var pick = document.createElement("button");
      pick.type = "button";
      pick.className = "btn pick" + (base === current ? " primary" : "");
      pick.textContent = shown(base);
      if (base === current) {
        var tag = document.createElement("small");
        tag.textContent = "el último";
        pick.appendChild(tag);
      }
      pick.onclick = function () { open(base); };
      var drop = document.createElement("button");
      drop.type = "button";
      drop.className = "btn small";
      // "Quitar" asks once: OK pressed one row too far must not lose a server.
      drop.textContent = confirmForget === base ? "¿Quitar? OK otra vez" : "Quitar";
      drop.onclick = function () {
        if (confirmForget !== base) {
          confirmForget = base;
          drawSaved();
          focusText("¿Quitar? OK otra vez");
          return;
        }
        confirmForget = "";
        forget(base);
        drawSaved();
        $("server").focus();
      };
      li.appendChild(pick);
      li.appendChild(drop);
      ul.appendChild(li);
    });
  }
  function focusText(text) {
    var b = document.querySelectorAll("#saved-list button");
    for (var i = 0; i < b.length; i++) if (b[i].textContent === text) { b[i].focus(); return; }
  }

  function ask(message) {
    clearTimeout(timer);
    document.removeEventListener("keydown", change);
    $("starting").hidden = true;
    $("ask").hidden = false;
    $("server").value = shown(localStorage.getItem(KEY) || normalize(window.NODO_DEFAULT_SERVER) || "");
    $("error").textContent = message || "";
    $("other").hidden = $("other-hint").hidden = !SERVICE;
    confirmForget = "";
    drawSaved();
    $("server").focus();
  }

  $("form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var base = normalize($("server").value);
    if (!base) {
      $("error").textContent = "Escriba la dirección que le dio su proveedor, por ejemplo 10.0.0.1:8080.";
      return;
    }
    open(base);
  });
  $("other").addEventListener("click", openDirect);

  // The remote: up and down (and left and right outside the text field) walk the controls in order, as the Android
  // app's focus does; Back goes to the server in use, or closes the app when there is none.
  var BACK = { 461: true, 10009: true, 27: true };
  document.addEventListener("keydown", function (ev) {
    if ($("ask").hidden) return;
    var k = ev.keyCode;
    var items = Array.prototype.slice.call(document.querySelectorAll("#ask input, #ask button"));
    var at = items.indexOf(document.activeElement);
    var inText = document.activeElement === $("server");
    var step = k === 40 || (k === 39 && !inText) ? 1 : k === 38 || (k === 37 && !inText) ? -1 : 0;
    if (step) {
      ev.preventDefault();
      var next = items[Math.max(0, Math.min(items.length - 1, (at < 0 ? 0 : at + step)))];
      if (next) next.focus();
      return;
    }
    if (BACK[k] && !(k === 27 && inText && $("server").value)) {
      ev.preventDefault();
      var current = normalize(localStorage.getItem(KEY)), line = lastDirect();
      if (line) starting(line.name, openDirect);
      else if (current) startNodo(current);
      else if (app) app.exit();
      else try { window.close(); } catch (e) { /* the TV's own Back still leaves */ }
    }
  });

  // Samsung: the number and channel keys reach an app only once registered. They are registered here, where the
  // tizen object exists; whether they still arrive on the server's page is to be checked on a real TV (arrows, OK and
  // Back always do).
  try {
    if (window.tizen && tizen.tvinputdevice) {
      tizen.tvinputdevice.registerKeyBatch(["0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "ChannelUp", "ChannelDown", "Info"]);
    }
  } catch (e) { /* an older model: arrows, OK and Back still work */ }

  function start() {
    // A package made for one operator's server (NODO_SERVER) goes straight there the first time.
    var saved = normalize(localStorage.getItem(KEY)) || normalize(window.NODO_DEFAULT_SERVER);
    var line = lastDirect();
    // Back from Nodo TV (this session already opened it): the viewer wants another server.
    // ?cambiar=1: the Windows app's «Cambiar servidor» when the server does not answer.
    if (sessionStorage.getItem("nodo.left") || /[?&]cambiar=1/.test(location.search)) ask("");
    else if (line) starting(line.name, openDirect);
    else if (saved) startNodo(saved);
    else ask("");
  }
  // The Windows app's local address can change (Windows reserves some ports): this page's storage then starts empty,
  // and the list comes back from the app's copy.
  if (app && typeof app.saved === "function" && servers().length === 0) {
    app.saved().then(function (s) {
      if (s && s.list && s.list.length) {
        localStorage.setItem(LIST, JSON.stringify(s.list.slice(0, 8)));
        if (s.current) localStorage.setItem(KEY, s.current);
      }
      start();
    }, start);
  } else {
    start();
  }
})();
