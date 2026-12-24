// Nodo TV: the light web app of Nodo (browser, LG webOS and Samsung Tizen). It speaks the device API (/nodo/v1,
// described in /nodo/v1/openapi.yaml) and plays HLS: natively where the browser can (Safari, the TVs), with hls.js
// elsewhere. Plain ES2015 with promises, no build step, so older TV browsers run it as it is. The screens follow the
// design in .claude/plan/diseno-tv.
(function () {
  "use strict";

  // ---- Older TV browsers (LG webOS 5 and older Tizen run Chrome 68 or less) ----
  // They lack :focus-visible (no ring would show where the remote is) and the gap of flex boxes (every row of the
  // design would touch). The first gets a plain :focus ring; the second is drawn with margins on the children of
  // each flex box that asks for a gap, kept in step as the screens change. Newer browsers skip all of it.
  (function oldBrowsers() {
    var root = document.documentElement;
    try { document.querySelector(":focus-visible"); } catch (e) { root.className += " old-focus"; }
    var probe = document.createElement("div");
    probe.style.cssText = "display:flex;flex-direction:column;gap:1px;position:absolute;visibility:hidden";
    probe.appendChild(document.createElement("div"));
    probe.appendChild(document.createElement("div"));
    root.appendChild(probe);
    var flexGap = probe.scrollHeight === 1;
    root.removeChild(probe);
    if (flexGap) return;
    root.className += " old-gap";
    var px = function (v) { var n = parseFloat(v); return isNaN(n) ? 0 : n; };
    function lay(box) {
      var cs = getComputedStyle(box);
      if (cs.display !== "flex" && cs.display !== "inline-flex") return;
      var col = px(cs.columnGap), row = px(cs.rowGap);
      var dir = cs.flexDirection, wrap = cs.flexWrap !== "nowrap";
      var vertical = dir.indexOf("column") === 0, reverse = dir.indexOf("reverse") > 0;
      if (!col && !row && !vertical) return;
      // The items: shown elements and bare text (an icon then its words). Text takes no margin, so the gap between
      // two items goes after the first when it is an element, else before the second.
      var items = [];
      for (var n = box.firstChild; n; n = n.nextSibling) {
        if (n.nodeType === 3) { if (/\S/.test(n.nodeValue)) items.push(n); continue; }
        if (n.nodeType !== 1) continue;
        var ns = n.style;
        ns.marginLeft = ns.marginRight = ns.marginTop = ns.marginBottom = "";
        if (n.hidden) continue;
        var ncs = getComputedStyle(n);
        if (ncs.display === "none" || ncs.position === "absolute" || ncs.position === "fixed") continue;
        items.push(n);
      }
      // Chrome 68 lets the items of a column shrink below their content, so they ride over each other; newer browsers
      // keep each at least as tall as what it holds (min-height: auto). Do the same, except for the parts that scroll
      // or set a minimum of their own.
      if (vertical) for (var v = 0; v < items.length; v++) {
        var vi = items[v];
        if (vi.nodeType !== 1) continue;
        var vcs = getComputedStyle(vi);
        if (vcs.minHeight === "auto" && vcs.overflowY === "visible" && vcs.flexShrink !== "0") vi.style.flexShrink = "0";
      }
      var start = vertical ? (reverse ? "marginBottom" : "marginTop") : (reverse ? "marginRight" : "marginLeft");
      var end = vertical ? (reverse ? "marginTop" : "marginBottom") : (reverse ? "marginLeft" : "marginRight");
      var gap = (vertical ? row : col) + "px";
      // Margins only for a gap there is: a zero would cover the margins the style sheet gives.
      if (wrap ? !col && !row : !(vertical ? row : col)) return;
      for (var i = 0; i < items.length; i++) {
        var it = items[i];
        if (wrap) {
          if (it.nodeType === 1) {
            if (col && !vertical) it.style.marginLeft = col + "px";
            if (row && (i || !vertical)) it.style.marginTop = row + "px";
          }
          continue;
        }
        if (i === items.length - 1) break;
        if (it.nodeType === 1) it.style[end] = gap;
        else if (items[i + 1].nodeType === 1) items[i + 1].style[start] = gap;
      }
      if (wrap && !vertical) { if (col) box.style.marginLeft = -col + "px"; if (row) box.style.marginTop = -row + "px"; }
    }
    // A box whose children changed is laid again with what came in; a class or hidden flip only touches the element
    // and its box, so a key press in a long list costs a couple of elements, not the list.
    var shallow = [], deep = [];
    function flush() {
      var s = shallow, d = deep;
      shallow = []; deep = [];
      for (var i = 0; i < d.length; i++) {
        lay(d[i]);
        var all = d[i].querySelectorAll("*");
        for (var j = 0; j < all.length; j++) lay(all[j]);
      }
      for (var k = 0; k < s.length; k++) lay(s[k]);
    }
    function queue(list, el) {
      if (!el || el.nodeType !== 1 || list.indexOf(el) >= 0) return;
      list.push(el);
    }
    function start() {
      queue(deep, document.body);
      flush();
      new MutationObserver(function (records) {
        for (var i = 0; i < records.length; i++) {
          var r = records[i];
          if (r.type === "childList") {
            queue(shallow, r.target);
            for (var n = 0; n < r.addedNodes.length; n++) queue(deep, r.addedNodes[n]);
          } else {
            queue(shallow, r.target);
            queue(shallow, r.target.parentNode);
          }
        }
        // Laid out here, before the browser paints: a list drawn again (Opciones on each change, the steps of the
        // network test) never shows a frame without its gaps, which made the rest jump. Margins are styles, which
        // this observer does not watch, so laying out never calls it again.
        flush();
      }).observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ["hidden", "class"] });
    }
    if (document.body) start(); else document.addEventListener("DOMContentLoaded", start);
  })();

  var API = "/nodo/v1";
  var KEY_TOKEN = "nodo.tv.token";
  var KEY_INSTALL = "nodo.tv.install";
  var KEY_LAST = "nodo.tv.last";
  var KEY_FAV = "nodo.tv.fav";
  var KEY_REMIND = "nodo.tv.remind";
  var KEY_KIDS_OFF = "nodo.tv.kidsOff";
  var KEY_KIDS_PIN = "nodo.tv.kidsPin"; // the family's PIN, chosen on this TV the first time it leaves kids mode
  var KEY_KIDS_BED = "nodo.tv.kidsBed"; // bedtime "HH:MM", or empty
  var KEY_BED_OK = "nodo.tv.bedOk";
  var KEY_MSG_SEEN = "nodo.tv.msgSeen"; // {day, n: {id: times}, t: {id: unix}}: the operator's messages shown today, and when last
  var KEY_MSG_ONCE = "nodo.tv.msgOnce"; // ids of single-time messages this TV already showed (the server keeps them too)
  var KEY_MSG_REMIND = "nodo.tv.msgRemind"; // ids of live events the family asked to be reminded of
  var KEY_GUIDE_REMIND = "nodo.tv.guideRemind"; // [{key, start, title}]: programmes of the guide to tell when they begin
  var KEY_LOCK = "nodo.tv.lock"; // "1": the remote and the screen do nothing until OK is held 3 s (kept on power-off)
  var KEY_KIDS_LIMIT = "nodo.tv.kidsLimit"; // screen time a day in kids mode, in minutes; empty: no limit
  var KEY_KIDS_USED = "nodo.tv.kidsUsed"; // {day, sec, extra}: what kids mode watched today, and minutes an adult added // until when (ms) an adult let kids mode go on past bedtime
  var KEY_KIDS_PICK = "nodo.tv.kidsPick"; // {add: [keys], del: [keys]}: what the family changed in kids mode
  var KEY_PREFS = "nodo.tv.prefs";
  var KEY_XC = "nodo.tv.xtream"; // {sid, name, user, pass}: the line of «Otro servidor» (sid "" is this Nodo), or nothing
  var APP_VERSION = "web-0.3";
  // The build this page runs (the ?v= the server put on tv.js); empty when the app carries its own files.
  var WEB_BUILD = (function () {
    var s = document.querySelector('script[src*="tv.js"]');
    var v = s && /[?&]v=([^&]+)/.exec(s.getAttribute("src") || "");
    return v ? v[1] : "";
  })();
  // ISO 639-2 codes as the viewer reads them.
  var LANGS = { spa: "Español", esl: "Español", eng: "Inglés", por: "Portugués", fra: "Francés", fre: "Francés", deu: "Alemán", ger: "Alemán",
    ita: "Italiano", jpn: "Japonés", kor: "Coreano", zho: "Chino", chi: "Chino", rus: "Ruso", ara: "Árabe", heb: "Hebreo", nld: "Neerlandés",
    dut: "Neerlandés", qaa: "Original", und: "Sin indicar", mul: "Varios" };
  var KINDS = { navegador: "Navegador", webos: "LG webOS", tizen: "Samsung Tizen", windows: "Windows" };
  function langName(c) { return LANGS[c] || (c ? c.toUpperCase() : "Original"); }
  var PALETTE = ["#FFC83D", "#4DA3FF", "#3DDC97", "#B48CFF", "#FF9F43", "#FFB27A", "#FF8FB8", "#5EC8F2", "#7ED957"];
  var KIDS_PALETTE = ["#FF9F43", "#FF8A8A", "#5EC8F2", "#C9A0FF", "#FF8FB8", "#7ED957"];
  var TILES = 6; // tiles in the strip of a 1280x720 screen
  var GUIDE_ROWS = 5;
  var RETRY_SECONDS = 10;

  var $ = function (id) { return document.getElementById(id); };
  // Opened by a packaged app (?app=webos|tizen|windows): the kind of device, and a way back to its launcher.
  var fromApp = (/[?&]app=(webos|tizen|tv|windows)\b/.exec(location.search) || [])[1] || "";
  var kind = fromApp === "webos" || fromApp === "tizen" || fromApp === "windows" ? fromApp : /Web0S|webOS/i.test(navigator.userAgent) ? "webos" : /Tizen/i.test(navigator.userAgent) ? "tizen" : "navegador";
  if (kind === "windows" && window.nodoPlay) document.documentElement.classList.add("app-windows");
  // Opened by the packaged LG or Samsung app without a Nodo (?direct=1, from the app's own files): only «Otro servidor»,
  // with the servers of the Nodo service's list for the apps, each asked directly. The app's launcher leaves the
  // service's address in nodo.service.
  var DIRECT = !!fromApp && /[?&]direct=1\b/.test(location.search);
  // On a Nodo's page the Nodo names the service in GET /servidores (apps).
  var SERVICE = DIRECT ? (localStorage.getItem("nodo.service") || "").replace(/\/+$/, "") : "";
  var XC_LEAVE = DIRECT ? "Elegir otro servidor" : "Volver a Nodo";
  Array.prototype.forEach.call(document.querySelectorAll(".change-server"), function (b) {
    b.hidden = !fromApp;
    b.addEventListener("click", function () { history.back(); });
  });
  // A Samsung TV hands the colour and channel keys to the app only once it asks for them.
  try {
    if (window.tizen && window.tizen.tvinputdevice) {
      window.tizen.tvinputdevice.registerKeyBatch(["ColorF0Red", "ColorF1Green", "ColorF2Yellow", "ColorF3Blue", "ChannelUp", "ChannelDown", "Info", "Guide", "Tools",
        "0", "1", "2", "3", "4", "5", "6", "7", "8", "9"]);
    }
  } catch (e) { /* older firmware: the remote's basic keys still work */ }
  var video = $("video");
  var state = {
    token: localStorage.getItem(KEY_TOKEN) || "",
    config: null,
    account: null,
    statusSeen: null, // the lineup's status print that goes with config and account
    statement: null,
    support: "",
    lineup: null,
    etag: "",
    channels: [],
    current: -1,
    prev: -1, // Back goes to the channel before
    hls: null,
    pollTimer: 0,
    refreshTimer: 0,
    bannerTimer: 0,
    dial: "",
    dialTimer: 0,
    listSel: 0,
    listRow: "tiles", // tiles or cats: where the arrows of the strip move
    category: "",
    guideSel: 0,
    day: {}, // the programmes of a channel for the next hours, by key: { at, list }
    dayFocus: false, // ▶ moved the remote into the day of the channel
    daySel: 0,
    dayOff: 0, // which day the day panel shows: 0 today (from now), 1 tomorrow…
    kidsSel: 0,
    kidsEditSel: 0,
    attempt: 0,
    guide: {}, // now and next by channel key, from /guia
    guideAt: 0,
    attached: 0, // the attempt whose source the video element plays
    loading: false,
    failed: false, // the channel tuned did not play: the notice is up, or the viewer went to pick another
    payReminder: false,
    favs: readFavs(),
    net: { opens: 0, openSum: 0, stalls: 0, recoveries: 0, segBytes: 0, segSec: 0, watchedMin: 0, test: null },
    stallsRecent: 0,
    prefs: readPrefs(), // audio: default language ("" = as the channel comes); audioBy: per channel key; subs; subSize; start
    code: "",
    settingsSel: 0,
    gearFocus: false, // in the categories row: Ajustes has the focus
    catScroll: 0, // how far the categories row is scrolled
    view: "", // the full screen shown: boot, login, notice, pay, guide, kids; "" is the picture
    xc: xcSaved(), // Xtream mode: the line it plays; null is Nodo
    xcGuideAt: {},
  };

  // ---- the device API ----

  function call(method, path, body, headers) {
    if (DIRECT) return Promise.reject(new Error("Sin servidor Nodo.")); // nothing of Nodo's API without a Nodo
    var h = { Accept: "application/json" };
    if (state.token) h.Authorization = "Bearer " + state.token;
    if (body !== undefined) h["Content-Type"] = "application/json";
    for (var k in headers || {}) h[k] = headers[k];
    return fetch(API + path, { method: method, headers: h, body: body === undefined ? undefined : JSON.stringify(body) })
      .then(function (r) {
        if (r.status === 304) return { status: 304, headers: r.headers, data: null };
        return r.text().then(function (t) {
          var data = null;
          try { data = t ? JSON.parse(t) : null; } catch (e) { data = null; }
          return { status: r.status, headers: r.headers, data: data };
        });
      });
  }

  function installId() {
    var id = localStorage.getItem(KEY_INSTALL);
    if (!id) {
      var b = new Uint8Array(16);
      crypto.getRandomValues(b); // works on plain http too, unlike randomUUID
      id = "web-" + Array.prototype.map.call(b, function (x) { return ("0" + x.toString(16)).slice(-2); }).join("");
      localStorage.setItem(KEY_INSTALL, id);
    }
    return id;
  }

  function register() {
    var reg = { installId: installId(), kind: kind, model: kind === "windows" && window.nodoPlay ? "Nodo Play " + window.nodoPlay.version : navigator.userAgent.slice(0, 80), appVersion: APP_VERSION, tests: { hls: true } };
    return call("POST", "/equipos", reg).then(function (r) {
      if (r.status === 409) {
        // This installation is already enabled but lost its token: start as a new device.
        localStorage.removeItem(KEY_INSTALL);
        return register();
      }
      if (r.status !== 201 && r.status !== 200) throw problemOf(r, "No se pudo registrar el equipo.");
      state.token = r.data.token;
      localStorage.setItem(KEY_TOKEN, state.token);
      return r.data;
    });
  }

  function problemOf(r, fallback) {
    var d = r.data || {};
    var e = new Error(d.mensaje || fallback || d.detail || "Error " + r.status);
    e.status = r.status;
    e.problem = d;
    return e;
  }

  // ---- start: who am I, and am I enabled ----

  function start() {
    clearTimeout(state.pollTimer);
    if (DIRECT || (state.xc && state.xc.url)) return directStart();
    if (state.xc) return xcLoad(true);
    if (!state.support) {
      call("GET", "/sitio").then(function (r) { if (r.data && r.data.support) state.support = r.data.support; }).catch(function () {});
    }
    var first = state.token ? call("GET", "/equipo") : register().then(function (s) { return { status: 200, data: s }; });
    first.then(function (r) {
      if (r.status === 401) {
        state.token = "";
        localStorage.removeItem(KEY_TOKEN);
        return start();
      }
      if (r.status !== 200) throw problemOf(r, "El servidor no respondió como se esperaba.");
      return onStatus(r.data);
    }).catch(function (e) {
      offline(e.message, start);
    });
  }

  function onStatus(st) {
    if (st.state !== "habilitado") {
      if (state.view !== "login") showBoot(st);
      state.pollTimer = setTimeout(start, Math.max(3, st.pollSeconds || 5) * 1000);
      return;
    }
    applyStatus(st);
    state.code = st.code || "";
    if (state.view === "boot" || state.view === "login") show("");
    return loadLineup(true);
  }

  // applyStatus takes in how the device works and the account. The next lineup's status print is the one that goes
  // with them.
  function applyStatus(st) {
    state.config = st.config || {};
    // The operator turning kids mode off is how a family that forgot its PIN starts again.
    if (!state.config.kids) localStorage.removeItem(KEY_KIDS_PIN);
    state.account = st.account || null;
    if (state.account && state.account.support) state.support = state.account.support;
    state.statusSeen = null;
  }

  // recheckStatus asks /equipo again because the lineup says something changed in the panel, and applies it where
  // the viewer is: kids mode starts or ends, the payment reminder comes. The channel keeps playing otherwise.
  function recheckStatus() {
    var wasKids = !!(state.config && state.config.kids);
    call("GET", "/equipo").then(function (r) {
      if (r.status === 401 || (r.status === 200 && r.data && r.data.state !== "habilitado")) return start();
      if (r.status !== 200 || !r.data) return;
      var print = state.statusSeen;
      applyStatus(r.data);
      state.statusSeen = print;
      var isKids = !!state.config.kids;
      if (isKids && !wasKids) {
        sessionStorage.removeItem(KEY_KIDS_OFF); // a family that left kids mode before gets it as the operator says
        if (state.view === "" || state.view === "guide") showKids();
      } else if (!isKids && wasKids && (state.view === "kids" || state.view === "pin" || state.view === "bed")) {
        $("kids-banner").hidden = true;
        show("");
        tune(state.current >= 0 ? state.current : startIndex());
      }
      remindLater();
    }).catch(function () {});
  }

  function offline(message, retry) {
    // The browser's own words ("Failed to fetch", "NetworkError…") mean nothing to a viewer.
    var plain = message && !/fetch|network|load failed|timeout|abort/i.test(message) ? message + "\n" : "";
    showNotice({
      kind: "offline",
      title: "Sin conexión con el servidor",
      text: plain + "Revise que el equipo esté conectado a la red o al wifi. Lo intentamos de nuevo solos.",
      actions: [{ label: "Reintentar", primary: true, run: retry }],
      changeServer: true,
      retry: retry,
    });
  }

  // ---- Encendido and Login ----

  function showBoot(st) {
    stop();
    show("boot");
    var box = $("boot-code");
    box.innerHTML = "";
    var code = st.code || "····-····";
    box.setAttribute("aria-label", "Código " + code.split("").join(" "));
    code.split("").forEach(function (c) {
      box.appendChild(el("span", c === "-" ? "sep" : "", c === "-" ? "–" : c));
    });
    if (!$("boot").contains(document.activeElement)) $("boot-login").focus();
  }

  $("boot-login").addEventListener("click", function () {
    clearTimeout(state.pollTimer);
    show("login");
    $("login-error").textContent = "";
    $("login-user").focus();
  });
  // Without a Nodo the notes beside the form speak of the app, not of an operator's Nodo.
  if (DIRECT) {
    $("xt-notes").innerHTML = "";
    [["Canales en vivo", "Categorías, favoritos y lo que están dando ahora, con el usuario y la contraseña que le dio su proveedor."],
      ["La dirección de su proveedor", "La misma que usa en otras apps, por ejemplo proveedor.com:8080. Se comprueba que el servidor tenga licencia de Nodo."],
      ["Queda en esta TV", "La próxima vez la app entra sola. Para cambiar: Ajustes → Otro servidor."],
      ["¿Tiene un servidor Nodo?", "Ajustes → Cambiar de proveedor, y escriba la dirección que le dio su proveedor."]].forEach(function (n) {
      var d = el("div");
      d.appendChild(el("b", "", n[0]));
      d.appendChild(document.createTextNode(n[1]));
      $("xt-notes").appendChild(d);
    });
  }
  // «Otro servidor» is offered in plain sight: on the code screen, under the login and in Settings.
  $("boot-other").addEventListener("click", openXtream);
  $("login-other").addEventListener("click", openXtream);
  $("login-back").addEventListener("click", function () {
    show("boot");
    start();
  });
  $("login-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    $("login-error").textContent = "";
    if ($("login-user").value.trim().toLowerCase() === "xtream") { $("login-user").value = ""; openXtream(); return; }
    call("POST", "/equipo/acceso", { username: $("login-user").value.trim(), password: $("login-pass").value }).then(function (r) {
      if (r.status === 200) {
        $("login-pass").value = "";
        show("");
        return onStatus(r.data);
      }
      throw problemOf(r, r.status === 401 ? "Usuario o contraseña incorrectos." : r.status === 429 ? "Demasiados intentos. Espere unos minutos." : "");
    }).catch(function (e) {
      $("login-error").textContent = e.message;
    });
  });

  // ---- «Otro servidor»: the live channels of an Xtream Codes server ----
  // Like the Android app's: categories, channels in HLS, favourites and now and next. The viewer picks the server by
  // name from the ones the operator authorized (GET /servidores) and never sees or types an address: this Nodo's own
  // Xtream is asked directly, the others through this Nodo's relay (/tv/xc/…, by the server's id). Nodo's own
  // features (messages, payment, network test) need the Nodo API and are not in this mode.

  function xcSaved() {
    try {
      var x = JSON.parse(localStorage.getItem(KEY_XC) || "null");
      if (!x || !x.user || typeof x.sid !== "string") return null;
      return DIRECT && !x.url ? null : x; // a server of the apps' list carries its address (url) and service (svc)

    } catch (e) { return null; }
  }

  function xcQuery(x, action, extra) {
    return "username=" + encodeURIComponent(x.user) + "&password=" + encodeURIComponent(x.pass) + (action ? "&action=" + action : "") + (extra || "");
  }

  // Nodo Play for Windows opens a server of the apps' list through its own address on this computer: the page can
  // read it without cross-site rules, and the app's FFmpeg plays its channels with every audio.
  function xcLocal(x) {
    if (!x || !x.url || kind !== "windows" || !window.nodoPlay || typeof window.nodoPlay.server !== "function") return Promise.resolve(x);
    return window.nodoPlay.server(x.url).then(function (o) { x.local = o || ""; return x; }, function () { x.local = ""; return x; });
  }
  function xcBase(x) { return x.local || x.url; }

  // xcFetch asks this Nodo's own Xtream API, or another server's through the relay by its id.
  function xcFetch(x, q) {
    var via = x.sid && !x.url ? "relay" : "direct";
    var url = x.url ? xcBase(x) + "/player_api.php?" + q : x.sid ? "/tv/xc/api?s=" + encodeURIComponent(x.sid) + "&" + q : "/player_api.php?" + q;
    return fetch(url, { cache: "no-store" }).then(function (r) { return { via: via, r: r }; }, function () {
      // Some servers answer a wrong user or password without letting the page read it: it looks like no answer.
      throw new Error("No se pudo entrar a ese servidor. Revise el usuario y la contraseña, o pruebe de nuevo en un momento.");
    });
  }

  function xcApi(x, action, extra) {
    return xcFetch(x, xcQuery(x, action, extra)).then(function (o) {
      var r = o.r;
      return r.text().then(function (t) {
        var d = null;
        try { d = t ? JSON.parse(t) : null; } catch (e) { d = undefined; }
        if (o.via === "relay" && d && d.code && d.mensaje) throw new Error(d.mensaje);
        if (r.status === 401 || r.status === 403) throw new Error("Usuario o contraseña incorrectos.");
        if (!r.ok) throw new Error("El servidor respondió " + r.status + ".");
        if (d === undefined) throw new Error("El servidor respondió, pero no como se esperaba. Pruebe de nuevo en un momento.");
        return d;
      });
    });
  }

  function xcLogin(x) {
    return xcApi(x, "").then(function (d) {
      var info = d && d.user_info;
      if (!info) throw new Error("Ese servidor no respondió como se esperaba.");
      if (String(info.auth) !== "1") throw new Error("Usuario o contraseña incorrectos.");
      var st = String(info.status || "");
      if (st && st.toLowerCase() !== "active") throw new Error(st.toLowerCase() === "expired" ? "La cuenta venció." : "La cuenta está en pausa (" + st + ").");
      return info;
    });
  }

  function xcLive(x, id) {
    if (x.url) return xcBase(x) + "/live/" + encodeURIComponent(x.user) + "/" + encodeURIComponent(x.pass) + "/" + id + ".m3u8";
    if (x.sid) return "/tv/xc/live?s=" + encodeURIComponent(x.sid) + "&" + xcQuery(x) + "&id=" + id;
    return "/live/" + encodeURIComponent(x.user) + "/" + encodeURIComponent(x.pass) + "/" + id + ".m3u8";
  }

  function xcLineup(x) {
    return Promise.all([xcApi(x, "get_live_categories"), xcApi(x, "get_live_streams")]).then(function (res) {
      var cats = (res[0] || []).map(function (c) { return { id: String(c.category_id), name: String(c.category_name || "") }; });
      var seen = {}, pos = 0, chans = [];
      (res[1] || []).forEach(function (s) {
        if ((s.stream_type || "live") !== "live") return;
        pos++;
        var num = Number(s.num) > 0 ? Number(s.num) : pos;
        if (seen[num]) return;
        seen[num] = true;
        var id = Number(s.stream_id);
        chans.push({ id: id, key: "xt:" + id, num: num, name: String(s.name || "Canal " + num), category: String(s.category_id || ""),
          logo: s.stream_icon || "", audio: [], subtitles: [], deliveries: xcDeliveries(x, id) });
      });
      chans.sort(function (a, b) { return a.num - b.num; });
      return { version: "xtream", watch: true, cut: false, categories: cats, channels: chans };
    });
  }

  function xcLoad(play) {
    clearTimeout(state.pollTimer);
    clearTimeout(state.refreshTimer);
    var x = state.xc;
    state.refreshTimer = setTimeout(function () { xcLoad(false); }, 30 * 60 * 1000);
    var again = function () { xcLoad(true); };
    return xcLogin(x).then(function () { return xcLineup(x); }).then(function (l) {
      if (state.xc !== x) return;
      localStorage.setItem(KEY_XC, JSON.stringify(x));
      state.lineup = l;
      keepLogos(state.channels);
      state.channels = l.channels;
      state.config = null;
      state.account = null;
      if (!state.channels.length) {
        showNotice({ title: "Esta cuenta no tiene canales", text: "Ese servidor no devolvió canales en vivo para esta cuenta.", retry: again, quiet: true,
          actions: [{ label: XC_LEAVE, run: xcExit }] });
        return;
      }
      if (state.view !== "" && state.view !== "settings" && state.view !== "guide") show("");
      if (play || state.current < 0) tune(startIndex());
      else if (state.current >= state.channels.length) tune(0);
    }).catch(function (e) {
      if (state.xc !== x) return;
      stop();
      showNotice({ kind: "offline", title: "No se pudo entrar a ese servidor", text: e.message, retry: again,
        actions: [{ label: "Reintentar", primary: true, run: again }, { label: XC_LEAVE, run: xcExit }] });
    });
  }

  function xcExit() {
    localStorage.removeItem(KEY_XC);
    localStorage.removeItem(KEY_LAST);
    state.xc = null;
    stop();
    state.channels = [];
    state.current = -1;
    state.lineup = null;
    state.etag = "";
    state.guide = {};
    state.day = {};
    state.xcGuideAt = {};
    if (DIRECT) { openXtream(); return; }
    show("");
    start();
  }

  // ---- a server typed by its address: the Nodo service says whether it is enabled for the apps ----

  // The Windows app's FFmpeg takes the channel as MPEG-TS first (it holds on through cuts), HLS when that fails.
  function xcDeliveries(x, id) {
    var hls = { type: "hls", url: xcLive(x, id) };
    if (!x.local) return [hls];
    return [{ type: "http-ts", url: hls.url.replace(/\.m3u8$/, ".ts") }, hls];
  }
  var ADDR = "__addr"; // the picker's entry for typing an address
  function addrMode() { return DIRECT || xtPick.sid === ADDR; }
  function showAddr() {
    $("xt-pick-row").hidden = DIRECT;
    $("xt-addr-row").hidden = !addrMode();
  }

  // directCheck asks the service about the address typed (or saved): {disponible, id, nombre, url, mensaje}.
  function directCheck(server, svc) {
    svc = svc || SERVICE;
    if (!svc) return Promise.reject(new Error("Esta app no puede comprobar servidores."));
    return fetch(svc + "/api/v1/apps/check?app=" + kind + "&server=" + encodeURIComponent(server), { cache: "no-store" }).then(function (r) {
      if (r.status === 429) throw new Error("Demasiados intentos. Pruebe de nuevo en un minuto.");
      return r.json();
    }, function () {
      var e = new Error("No se pudo comprobar el servidor. Revise la conexión de la TV.");
      e.offline = true;
      throw e;
    }).then(function (d) {
      if (!d || !d.disponible || !d.url) {
        var e = new Error((d && d.mensaje) || "Ese servidor no tiene una licencia activa de Nodo.");
        e.gone = true;
        throw e;
      }
      return d;
    });
  }

  function directStart() {
    var x = state.xc;
    if (!x) { openXtream(); return; }
    // Each start checks the server again: one that loses its license stops opening. Without an answer the saved
    // address is used.
    return directCheck(x.addr || x.url, x.svc).then(function (d) {
      if (state.xc === x) { x.url = String(d.url).replace(/\/+$/, ""); x.name = d.nombre; }
      return xcLocal(x).then(function () { return xcLoad(true); });
    }, function (e) {
      if (!e.gone) return xcLocal(x).then(function () { return xcLoad(true); });
      localStorage.removeItem(KEY_XC);
      state.xc = null;
      openXtream();
      $("xt-addr").value = x.addr || "";
      $("xt-error").textContent = e.message;
    });
  }

  // Back to the app's first screen, to type a Nodo server's address instead.
  function toLauncher() {
    localStorage.setItem("nodo.mode", "nodo");
    sessionStorage.setItem("nodo.left", "1");
    location.href = "../index.html";
  }

  function xcB64(s) {
    try { return decodeURIComponent(escape(atob(s || ""))); } catch (e) { return s || ""; }
  }

  // xcEpg is a channel's programmes from now on (get_short_epg), as the guide keeps them.
  function xcEpg(ch, limit) {
    return xcApi(state.xc, "get_short_epg", "&stream_id=" + ch.id + "&limit=" + limit).then(function (d) {
      var t = Date.now() / 1000;
      return ((d && d.epg_listings) || []).map(function (p) {
        return { title: xcB64(p.title), desc: xcB64(p.description), start: Number(p.start_timestamp) || 0, end: Number(p.stop_timestamp) || 0 };
      }).filter(function (p) { return p.title && (!p.end || p.end > t); });
    });
  }

  // xcGuide fills now and next for the channel on screen and, in the guide, the rows around the one picked.
  function xcGuide(force) {
    var want = [], now = Date.now();
    var add = function (i) { var c = state.channels[i]; if (c && want.indexOf(c) < 0) want.push(c); };
    add(state.current);
    if (state.view === "guide") for (var i = -2; i <= 3; i++) add(state.guideSel + i);
    want.forEach(function (c) {
      if (now - (state.xcGuideAt[c.key] || 0) < (force ? 60000 : 300000)) return;
      state.xcGuideAt[c.key] = now;
      xcEpg(c, 2).then(function (list) {
        state.guide[c.key] = { key: c.key, now: list[0] || null, next: list[1] || null };
        var cur = state.channels[state.current];
        if (cur && cur.key === c.key && !$("banner").hidden) fillGuide(cur);
        if (state.view === "guide") renderGuide();
      }).catch(function () {});
    });
  }

  // The servers to pick from: this Nodo first, then the ones the operator authorized, by name and logo.
  var xtPick = { list: [], sid: "", name: "" };
  function openXtream() {
    clearTimeout(state.pollTimer);
    var x = state.xc || {};
    xtPick.sid = x.url && !DIRECT ? ADDR : x.sid || "";
    xtPick.name = x.name || "";
    $("xt-find").value = "";
    $("xt-addr").value = x.addr || "";
    $("xt-user").value = x.user || "";
    $("xt-pass").value = "";
    $("xt-error").textContent = "";
    xtPick.list = [{ id: "", nombre: "Este mismo servidor" }];
    xtPick.loaded = DIRECT;
    closeServers(false);
    showAddr();
    show("xtream");
    if (DIRECT) { $("xt-addr").focus(); return; } // without a Nodo the viewer types the address, nothing is listed
    renderCurrent();
    $("xt-server").focus();
    // On a Nodo: this Nodo, the servers its license authorized (through its relay) and, when the Nodo names the
    // service, another address typed by the viewer.
    call("GET", "/servidores").then(function (r) {
      var svc = r.data && r.data.apps;
      if (svc) SERVICE = String(svc).replace(/\/+$/, "");
      xtPick.list = [{ id: "", nombre: "Este mismo servidor" }].concat((r.data && r.data.servidores) || []);
      if (SERVICE) xtPick.list.push({ id: ADDR, nombre: "Otra dirección (escribirla)" });
      xtPick.loaded = true;
      renderCurrent();
      showAddr();
      if (!$("xt-drop").hidden) renderServers();
    }).catch(function () {
      xtPick.loaded = true;
      renderCurrent();
    });
  }

  // A server's picture: its logo, or its first letter ("N" for this Nodo).
  function serverMark(s) {
    if (s.logo) {
      var img = el("img");
      img.alt = "";
      img.src = s.logo;
      return img;
    }
    return el("i", "", s.id === ADDR ? "+" : s.id ? s.nombre.slice(0, 1).toUpperCase() : "N");
  }
  function pickedServer() {
    for (var i = 0; i < xtPick.list.length; i++) if (xtPick.list[i].id === xtPick.sid) return xtPick.list[i];
    return DIRECT ? null : xtPick.list[0]; // without a Nodo there is no server until one is picked
  }
  // The select's face: the chosen server and how many there are to choose from.
  function renderCurrent() {
    var b = $("xt-server"), s = pickedServer();
    b.innerHTML = "";
    if (s) {
      b.appendChild(serverMark(s));
      b.appendChild(el("span", "", s.nombre));
    } else {
      b.appendChild(el("i", "", "?"));
      b.appendChild(el("span", "", xtPick.list.length ? "Elija un servidor" : xtPick.loaded ? "No hay servidores disponibles" : "Buscando servidores…"));
    }
    var n = xtPick.list.filter(function (s) { return s.id !== ADDR; }).length;
    b.appendChild(el("b", "", n > 1 ? n + " servidores" : ""));
    b.appendChild(el("em", "chev")); // drawn by CSS: the TVs' fonts lack the arrow characters
  }
  function openServers() {
    $("xt-find").value = "";
    $("xt-drop").hidden = false;
    $("xt-server").setAttribute("aria-expanded", "true");
    renderServers();
    var on = $("xt-servers").querySelector("button.on") || $("xt-servers").querySelector("button");
    if (on) on.focus();
  }
  function closeServers(focusSelect) {
    $("xt-drop").hidden = true;
    $("xt-server").setAttribute("aria-expanded", "false");
    if (focusSelect) $("xt-server").focus();
  }
  function renderServers() {
    var box = $("xt-servers"), q = $("xt-find").value.trim().toLowerCase();
    $("xt-find").hidden = xtPick.list.length < 6; // a short list needs no search
    box.innerHTML = "";
    var shown = xtPick.list.filter(function (s) { return !q || s.nombre.toLowerCase().indexOf(q) >= 0; });
    if (!shown.length) box.appendChild(el("p", "empty", xtPick.list.length ? "Ningún servidor con ese nombre." : "Todavía no hay servidores disponibles."));
    shown.forEach(function (s) {
      var b = el("button", s.id === xtPick.sid ? "on" : "");
      b.type = "button";
      b.setAttribute("role", "option");
      b.setAttribute("aria-selected", s.id === xtPick.sid ? "true" : "false");
      b.appendChild(serverMark(s));
      b.appendChild(el("span", "", s.nombre));
      b.addEventListener("click", function () {
        xtPick.sid = s.id;
        xtPick.name = s.id ? s.nombre : "";
        closeServers(false);
        renderCurrent();
        showAddr();
        (s.id === ADDR ? $("xt-addr") : $("xt-user")).focus();
      });
      box.appendChild(b);
    });
  }
  $("xt-server").addEventListener("click", function () {
    if ($("xt-drop").hidden) openServers(); else closeServers(true);
  });
  $("xt-find").addEventListener("input", renderServers);
  // A tap or click outside the open list closes it.
  document.addEventListener("click", function (ev) {
    if (!$("xt-drop").hidden && !ev.target.closest(".xt-select")) closeServers(false);
  });

  $("xt-back").addEventListener("click", function () {
    if (state.channels.length) { show(""); return; }
    if (DIRECT) { toLauncher(); return; }
    show("boot");
    start();
  });
  $("xt-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var x = { sid: xtPick.sid, name: xtPick.name, user: $("xt-user").value.trim(), pass: $("xt-pass").value };
    var go = $("xt-go");
    if (go.disabled) return;
    $("xt-error").textContent = "";
    var addr = $("xt-addr").value.trim();
    if (addrMode() && !addr) {
      $("xt-error").textContent = "Escriba la dirección del servidor que le dio su proveedor.";
      $("xt-addr").focus();
      return;
    }
    go.disabled = true;
    go.textContent = addrMode() ? "Comprobando…" : "Entrando…";
    // A typed address goes in only if the Nodo service says the server is enabled; then it is asked directly.
    (addrMode() ? directCheck(addr).then(function (d) {
      x.sid = d.id;
      x.name = d.nombre;
      x.url = String(d.url).replace(/\/+$/, "");
      x.svc = SERVICE;
      x.addr = addr;
      go.textContent = "Entrando…";
      return xcLocal(x);
    }) : Promise.resolve()).then(function () {
      return xcLogin(x);
    }).then(function () {
      stop();
      state.xc = x;
      state.current = -1;
      state.etag = "";
      state.guide = {};
      state.day = {};
      state.xcGuideAt = {};
      localStorage.removeItem(KEY_LAST);
      $("xt-pass").value = "";
      return xcLoad(true);
    }).catch(function (e) {
      $("xt-error").textContent = e.message;
    }).then(function () {
      go.disabled = false;
      go.textContent = "Entrar";
    });
  });

  // Shortcuts besides the buttons: ▲ ▼ ▲ ▼ ▲ (arrows or channel keys) within 5 s on the code, login, notice or settings
  // screens, or 7 quick taps on the title of the code or login screen (a phone).
  var combo = { seq: "", at: 0 };
  function comboKey(k) {
    var d = k === 38 || k === 33 || k === 427 ? "u" : k === 40 || k === 34 || k === 428 ? "d" : "";
    if (!d) { combo.seq = ""; return false; }
    if (["boot", "login", "notice", "settings"].indexOf(state.view) < 0) return false;
    var now = Date.now();
    if (now - combo.at > 5000) { combo.seq = ""; combo.at = now; }
    combo.seq += d;
    if (combo.seq.slice(-5) !== "ududu") return false;
    combo.seq = "";
    return true;
  }
  [document.querySelector("#boot h1"), document.querySelector("#login h1")].forEach(function (h) {
    var taps = 0, last = 0;
    h.addEventListener("click", function () {
      var now = Date.now();
      taps = now - last < 1500 ? taps + 1 : 1;
      last = now;
      if (taps >= 7) { taps = 0; openXtream(); }
    });
  });

  // ---- the lineup ----

  function loadLineup(play) {
    if (state.xc) return xcLoad(play);
    clearTimeout(state.refreshTimer);
    // Every minute: an unchanged lineup is a 304 of a few bytes, and a change in the panel shows within it.
    state.refreshTimer = setTimeout(function () { loadLineup(false); }, 60 * 1000);
    var headers = state.etag ? { "If-None-Match": state.etag } : {};
    return call("GET", "/canales", undefined, headers).then(function (r) {
      if (r.status === 401) return start();
      if (r.status === 304) return;
      if (r.status !== 200) throw problemOf(r, "No se pudo leer la lista de canales.");
      state.etag = r.headers.get("ETag") || "";
      state.lineup = r.data;
      listen(r.data.events);
      keepLogos(state.channels);
      state.channels = r.data.channels || [];
      var print = r.data.status || "";
      if (state.statusSeen === null) state.statusSeen = print;
      else if (print !== state.statusSeen) { state.statusSeen = print; recheckStatus(); }
      if (!r.data.watch) {
        if (state.cutWatching && r.data.cut && state.channels.length) return; // still cut: the operator's channel goes on
        leaveCutChannel(false);
        return showAccount();
      }
      if (state.cutWatching) leaveCutChannel(false);
      if (state.channels.length === 0) {
        showNotice({ title: "Todavía no hay canales", text: "Su paquete todavía no tiene canales. En cuanto el operador los agregue, aparecen solos.", retry: function () { loadLineup(true); }, quiet: true });
        return;
      }
      if (state.view === "pay" || state.view === "notice") show("");
      if (kidsMode() && (play || state.current < 0)) {
        showKids();
      } else if (play || state.current < 0) {
        tune(startIndex());
      } else if (state.current >= state.channels.length) {
        tune(0);
      }
      remindLater();
      if (play) loadRadios();
      // Black-and-white logos (the operator's option): gallery logos already come grey, CSS greys the outside ones.
      document.body.classList.toggle("mono-logos", !!r.data.monoLogos);
      // Nodo was updated while this page stayed open: reload with the new app at the next quiet moment.
      if (r.data.web && WEB_BUILD && r.data.web !== WEB_BUILD) state.newBuild = true;
      // At start, a message that waited for this TV (a single-time one, the switch-on notice) comes up once the channel plays.
      if (play) loadMessages().then(function () { setTimeout(messageNow, 7000); });
    }).catch(function (e) {
      offline(e.message, function () { loadLineup(true); });
    });
  }

  function startIndex() {
    var i, fixed = operatorStart();
    for (i = 0; fixed && i < state.channels.length; i++) if (state.channels[i].id === fixed) return i;
    var last = state.prefs.start === "first" ? "" : localStorage.getItem(KEY_LAST);
    for (i = 0; last && i < state.channels.length; i++) if (state.channels[i].key === last) return i;
    var first = state.config && state.config.startChannel;
    for (i = 0; first && i < state.channels.length; i++) if (state.channels[i].id === first) return i;
    return 0;
  }

  // operatorStart is the channel the operator fixed for every switch-on, or 0 when the viewer decides.
  function operatorStart() {
    var c = state.config;
    return c && c.startAlways && c.startChannel ? c.startChannel : 0;
  }

  // ---- the account: Pago, and the reminder ----

  function money(a) {
    if (!a.balance) return "";
    var sym = { GTQ: "Q", USD: "US$", MXN: "$", EUR: "€" }[a.currency];
    return sym ? sym + (sym.length > 1 ? " " : "") + a.balance : (a.currency ? a.currency + " " : "") + a.balance;
  }

  function dueOf(a) {
    var dates = (a.invoices || []).map(function (i) { return i.dueDate; }).filter(Boolean).sort();
    var d = null;
    var m = dates.length ? /^(\d{4})-(\d{2})-(\d{2})/.exec(dates[0]) : null;
    if (m) d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
    else if (a.expiresAt) d = new Date(a.expiresAt * 1000); // billed by Nodo itself
    if (!d) return null;
    var end = new Date(d.getFullYear(), d.getMonth(), d.getDate() + 1);
    return { text: d.toLocaleDateString("es", { day: "numeric", month: "long" }), past: Date.now() >= end.getTime() };
  }

  function statement() {
    return call("GET", "/equipo/cuenta").then(function (r) { return r.data || {}; });
  }

  function showAccount() {
    stop();
    var again = function () { state.etag = ""; loadLineup(true); };
    statement().then(function (a) {
      if (a.support) state.support = a.support;
      if (a.screen === "pago") return showPay(a, false);
      var texts = {
        instalacion: ["Su TV se está preparando", "Su servicio todavía no está activo. En cuanto el operador lo active, los canales aparecen solos."],
        sin_acceso: ["Este equipo no tiene canales", "La cuenta de este equipo no tiene acceso a los canales."],
      };
      var t = texts[a.screen] || texts.sin_acceso;
      showNotice({ kind: a.screen === "instalacion" ? "signal" : "blocked", title: t[0], text: t[1], retry: again, quiet: true });
    }).catch(function () {
      showNotice({ kind: "blocked", title: "Este equipo no tiene canales", text: "La cuenta de este equipo no tiene acceso a los canales.", retry: again, quiet: true });
    });
  }

  function fact(label, value, gold) {
    var d = el("div");
    d.appendChild(el("span", "", label));
    d.appendChild(el("b", gold ? "gold" : "", value));
    return d;
  }

  // showPay is the payment screen: the service paused (stopped), or how to pay a reminder (watching goes on behind).
  // fromReminder is true for a reminder, "account" for Mi cuenta (from Ajustes: the statement and signing out),
  // false for a paused service.
  function showPay(a, fromReminder) {
    var account = fromReminder === "account";
    state.payAccount = account;
    $("pay-pause").hidden = Boolean(fromReminder);
    $("pay-title").textContent = account ? "Mi cuenta" : fromReminder ? "Así puede pagar" : "Su servicio está en pausa";
    $("pay-text").textContent = account
      ? (a.balance ? "Tiene un saldo pendiente. Así puede pagarlo:" : a.unavailable ? "Ahora no se pudo consultar el saldo. Pruebe en un rato." : "Está al día. ¡Gracias!")
      : fromReminder
      ? "Sus canales siguen activos. Pague cuando pueda y el aviso deja de aparecer."
      : "Para volver a ver sus canales, pague el saldo pendiente. En cuanto se registre el pago, la TV vuelve sola.";
    var facts = $("pay-facts");
    facts.innerHTML = "";
    if (account) {
      var acc = state.account || {};
      if (acc.name || acc.user) facts.appendChild(fact("Abonado", acc.name ? acc.name + (acc.user ? " (" + acc.user + ")" : "") : acc.user));
      var states = { activo: acc.overdue ? "Activo · pago pendiente" : "Activo", corte: "En pausa por pago", pendiente: "Por activar", baja: "De baja" };
      if (acc.state) facts.appendChild(fact("Servicio", states[acc.state] || acc.state));
      if (!a.balance && !a.unavailable) facts.appendChild(fact("Saldo", "Sin saldo pendiente"));
    }
    if (a.balance) facts.appendChild(fact("Saldo pendiente", money(a), true));
    var due = dueOf(a);
    if (due) facts.appendChild(fact(account && !a.balance ? "Servicio hasta" : due.past ? "Venció el" : "Vence el", due.text));
    if (account) {
      (a.invoices || []).slice(0, 3).forEach(function (i) {
        facts.appendChild(fact("Factura " + (i.number || ""), (i.total || "") + (i.dueDate ? " · vence " + i.dueDate.slice(0, 10) : "")));
      });
      if (a.stale && a.updatedAt) facts.appendChild(fact("Consultado", new Date(a.updatedAt * 1000).toLocaleString("es", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" })));
    }
    $("pay-instr").textContent = a.instructions || "";
    $("pay-instr").hidden = !a.instructions;
    var accts = $("pay-accounts");
    accts.innerHTML = "";
    (a.accounts || []).slice(0, 4).forEach(function (x) {
      var row = el("div", "acct");
      row.appendChild(el("span", "bank", x.bank + (x.kind ? " · " + x.kind : "")));
      row.appendChild(el("b", "", x.number));
      if (x.holder) row.appendChild(el("span", "holder", "A nombre de " + x.holder));
      accts.appendChild(row);
    });
    accts.className = "accounts" + ((a.accounts || []).length > 2 ? " two" : "");
    accts.hidden = !accts.firstChild;
    var oldCard = $("pay-card");
    oldCard.parentNode.replaceChild(payCard(a), oldCard);
    $("pay-check").textContent = account ? "Volver" : fromReminder ? "Volver a la TV" : "Ya pagué: comprobar";
    // A cut subscriber may still watch the operator's channel, when the operator set one.
    var operator = !account && !fromReminder && state.lineup && state.lineup.cut && state.channels.length ? state.channels[0] : null;
    $("pay-operator").hidden = !operator;
    if (operator) $("pay-operator").textContent = "Ver " + operator.name;
    state.payReminder = Boolean(fromReminder);
    disarmLogout();
    $("pay-logout").hidden = !account || (state.account && state.account.kind === "sitio");
    show("pay");
    $("pay-check").focus();
    if (!fromReminder) {
      clearTimeout(state.pollTimer);
      state.pollTimer = setTimeout(function () { if (state.view === "pay") { state.etag = ""; loadLineup(true); } }, 60000);
    }
  }
  // payCard is the light card of the payment screen: a QR to pay from the phone, the payment reference, the phone.
  function payCard(a) {
    var card = el("div", "pay-card");
    card.id = "pay-card";
    var link = a.paymentLink && /^https:\/\//.test(a.paymentLink) ? a.paymentLink : "";
    var qr = a.qrImage && /^data:image\/(png|jpeg|webp);base64,/.test(a.qrImage) ? a.qrImage : a.qr ? qrPicture(a.qr) : "";
    if (qr) {
      card.appendChild(el("h2", "", "Pague desde su teléfono"));
      var img = el("img", "qr");
      img.alt = "Código QR de pago";
      img.src = qr;
      card.appendChild(img);
      if (a.qr && a.qr === link) card.appendChild(el("p", "small", link.replace(/^https:\/\//, "")));
    } else if (link) {
      card.appendChild(el("h2", "", "Pague en línea"));
      card.appendChild(el("p", "", link.replace(/^https:\/\//, "")));
    }
    if (a.paymentReference) {
      card.appendChild(el(qr ? "p" : "h2", "", qr ? "Su referencia de pago" : "Su referencia de pago"));
      card.appendChild(el("div", "ref", a.paymentReference));
    }
    if (!qr && !link && !a.paymentReference && state.support) {
      card.appendChild(el("h2", "", "¿Cómo pago?"));
      card.appendChild(el("p", "", "Llame y le decimos dónde pagar"));
      card.appendChild(el("div", "ref", state.support));
    } else if (state.support) {
      card.appendChild(el("span", "help", "¿Dudas? " + state.support));
    }
    card.hidden = !card.firstChild;
    return card;
  }

  // qrPicture draws text as a QR code (qrcode.js, MIT), as a picture the CSP lets in (data:).
  function qrPicture(text) {
    try {
      var q = window.qrcode(0, "M");
      window.qrcode.stringToBytes = window.qrcode.stringToBytesFuncs["UTF-8"];
      q.addData(text, "Byte");
      q.make();
      return q.createDataURL(8, 2);
    } catch (e) {
      return "";
    }
  }

  // watchCutChannel plays the operator's channel from the payment screen; Back or OK goes back to it.
  function watchCutChannel() {
    if (!state.channels.length) return;
    state.cutWatching = true;
    clearTimeout(state.pollTimer);
    show("");
    $("cut-ribbon").hidden = false;
    tune(0);
    // Look every minute whether the payment arrived: then every channel comes back by itself.
    clearInterval(state.cutPoll);
    state.cutPoll = setInterval(function () { state.etag = ""; loadLineup(true); }, 60000);
  }

  function leaveCutChannel(toPay) {
    if (!state.cutWatching) return;
    state.cutWatching = false;
    clearInterval(state.cutPoll);
    $("cut-ribbon").hidden = true;
    if (toPay) showAccount();
  }

  $("pay-operator").addEventListener("click", watchCutChannel);

  $("pay-check").addEventListener("click", function () {
    if (state.payAccount) { openSettings("Mi cuenta"); return; }
    show("");
    if (state.payReminder) return;
    state.etag = "";
    loadLineup(true);
  });

  function today() {
    var d = new Date();
    return d.getFullYear() + "-" + (d.getMonth() + 1) + "-" + d.getDate();
  }

  // remindLater shows the reminder once a day, a little after the picture comes.
  function remindLater() {
    if (!state.account || state.account.screen !== "recordatorio" || localStorage.getItem(KEY_REMIND) === today()) return;
    setTimeout(function () {
      if (state.view !== "" || !$("remind").hidden) return;
      statement().then(function (a) {
        state.statement = a;
        var due = dueOf(a);
        $("remind-title").textContent = due ? (due.past ? "Su pago venció el " : "Su pago vence el ") + due.text : "Tiene un pago pendiente";
        $("remind-sub").textContent = "Sus canales siguen activos." + (a.balance ? " Saldo pendiente: " + money(a) : "");
        $("remind").hidden = false;
        $("remind-ok").focus();
      }).catch(function () {});
    }, 4000);
  }
  function closeRemind() {
    $("remind").hidden = true;
    localStorage.setItem(KEY_REMIND, today());
  }
  $("remind-ok").addEventListener("click", function () {
    closeRemind();
    showPay(state.statement || {}, true);
  });
  $("remind-close").addEventListener("click", closeRemind);

  // ---- the operator's messages (plan §4.11) ----
  // One at a time, only over a channel that plays: never while it loads or the banner of a change is up, never over
  // a list or a screen, never in kids mode unless the message is for kids, and always closed with OK or Back. Each
  // shows at most maxPerDay times a day on this TV; a live event the family asked for comes back when it begins.

  var msgs = { list: [], on: null, timer: 0, booted: false, pics: {}, loaded: false };
  // A message sent now reaches every TV switched on within seconds: each one waits up to this long, at random, before
  // fetching its picture, so the pictures of hundreds of TVs do not all cross the network together with the channels.
  var PIC_SPREAD = 30000;
  var MSG_AGAIN = 3600; // seconds between two showings of one message

  function loadMessages() {
    if (state.xc) return Promise.resolve();
    return call("GET", "/mensajes").then(function (r) {
      if (r.status === 200 && r.data && r.data.messages) {
        msgs.list = r.data.messages;
        // Fetch the pictures ahead, so a message never opens with an empty frame (the address is cached for good). At
        // switch-on at once; a message that arrives later waits for its picture, fetched after a random pause.
        var first = !msgs.loaded;
        msgs.loaded = true;
        msgs.list.forEach(function (m) {
          if (!m.image || m.kind === "banner" || msgs.pics[m.image]) return;
          var url = m.image;
          msgs.pics[url] = "wait";
          setTimeout(function () {
            var img = new Image();
            img.onload = img.onerror = function () {
              msgs.pics[url] = "ok";
              if (!first) messageNow();
            };
            img.src = url;
          }, first ? 0 : Math.random() * PIC_SPREAD);
        });
      }
    }).catch(function () {});
  }

  function msgSeen() {
    try {
      var s = JSON.parse(localStorage.getItem(KEY_MSG_SEEN) || "{}");
      if (s.day === today() && s.n) { s.t = s.t || {}; return s; }
    } catch (e) {}
    return { day: today(), n: {}, t: {} };
  }

  function msgOnce() {
    try { return JSON.parse(localStorage.getItem(KEY_MSG_ONCE) || "[]"); } catch (e) { return []; }
  }

  function msgReminders() {
    try { return JSON.parse(localStorage.getItem(KEY_MSG_REMIND) || "[]"); } catch (e) { return []; }
  }

  function msgCount(m, what) {
    if (m.local) return; // a reminder of the guide: the operator has nothing to count
    call("POST", "/mensajes/" + m.id + "/" + what).catch(function () {});
  }

  function msgChannel(m) {
    for (var i = 0; i < state.channels.length; i++) if (state.channels[i].key === m.channel) return i;
    return -1;
  }

  function hhmm(unix) {
    var d = new Date(unix * 1000);
    return d.getHours() + ":" + String(d.getMinutes()).padStart(2, "0");
  }

  // quietNow tells whether a message may come up: a channel playing, nothing else on the screen.
  function quietNow() {
    return !locked() && state.view === "" && !state.loading && state.current >= 0 && $("banner").hidden && $("list").hidden &&
      $("remind").hidden && $("dial").hidden && !msgs.on && Date.now() - (state.lastKey || 0) > 4000;
  }

  /** Whether a message can open: no picture, or its picture is already on this TV. */
  function picReady(m) {
    return !m.image || m.kind === "banner" || msgs.pics[m.image] === "ok";
  }

  // nextMessage picks the message to show now, if any: a reminded event that began first, then the switch-on notice
  // (only once, after booting), then the rest in the operator's order.
  function nextMessage() {
    var seen = msgSeen(), now = Date.now() / 1000, reminded = msgReminders();
    var kids = kidsMode(), pick = null;
    // A programme of the guide the family asked for, that began up to ten minutes ago.
    guideReminders().forEach(function (r) {
      if (pick || kids || now < r.start - 30) return;
      var m = { id: "guia:" + r.key + ":" + r.start, local: r, kind: "evento", channel: r.key, title: r.title, eventAt: r.start };
      if (msgChannel(m) >= 0) pick = { m: m, begun: true, reminded: true };
    });
    if (pick) return pick;
    msgs.list.forEach(function (m) {
      if (pick || (kids && !m.kids)) return;
      var times = seen.n[m.id] || 0;
      var begun = m.kind === "evento" && now >= m.eventAt && now < m.eventAt + 3600;
      if (begun && reminded.indexOf(m.id) >= 0 && times < 99) pick = { m: m, begun: true, reminded: true };
    });
    if (pick) return pick;
    // A single-time message comes first: sent now for the TVs that are on, or waiting for this one to start.
    var done = msgOnce();
    msgs.list.forEach(function (m) {
      if (pick || !m.once || (kids && !m.kids) || done.indexOf(m.id) >= 0 || !picReady(m)) return;
      if (m.kind === "evento" && m.channel && msgChannel(m) < 0) return;
      pick = { m: m, begun: m.kind === "evento" && now >= m.eventAt };
    });
    if (pick) return pick;
    // The rest: the one shown fewest times today first (the operator's order breaks ties), and a message that already
    // came up waits an hour before it comes again, so three a day are spread over the day, not one after the other.
    var fewest = -1;
    msgs.list.forEach(function (m) {
      var times = seen.n[m.id] || 0;
      if (m.once || (kids && !m.kids) || times >= m.maxPerDay) return;
      if (times > 0 && now - (seen.t[m.id] || 0) < MSG_AGAIN) return;
      if (m.kind === "anuncio" && msgs.booted) return;
      if (m.kind !== "anuncio" && !picReady(m)) return; // the announcement at switch-on does not wait
      if (m.kind === "evento" && m.channel && msgChannel(m) < 0) return;
      if (fewest >= 0 && times >= fewest) return;
      fewest = times;
      pick = { m: m, begun: m.kind === "evento" && now >= m.eventAt };
    });
    return pick;
  }

  function showMessage(p) {
    var m = p.m, el = $("msg");
    msgs.on = p;
    if (m.local) { // told once: the reminder is done
      var rest = guideReminders().filter(function (r) { return !(r.key === m.local.key && r.start === m.local.start); });
      localStorage.setItem(KEY_GUIDE_REMIND, JSON.stringify(rest));
    }
    var seen = msgSeen();
    seen.n[m.id] = p.reminded ? 99 : (seen.n[m.id] || 0) + 1;
    seen.t[m.id] = Math.floor(Date.now() / 1000);
    localStorage.setItem(KEY_MSG_SEEN, JSON.stringify(seen));
    if (m.once) localStorage.setItem(KEY_MSG_ONCE, JSON.stringify(msgOnce().concat([m.id]).slice(-200)));
    msgCount(m, "visto");
    var size = m.kind === "banner" ? "line" : m.kind === "anuncio" ? "full" : "card";
    el.className = "msg " + size + (m.kind === "evento" ? " live" : "") + placeOf(m);
    $("msg-icon").textContent = { evento: "●", banner: "i", recordatorio: "!", anuncio: "★" }[m.kind] || "i";
    var ch = m.kind === "evento" ? state.channels[msgChannel(m)] : null;
    $("msg-kicker").textContent = m.local ? "Empieza ahora · su aviso" : m.kind !== "evento" ? "" : p.begun ? "Empieza ahora · en vivo" : "Hoy " + hhmm(m.eventAt) + " · en vivo";
    $("msg-title").textContent = m.title;
    $("msg-text").textContent = (m.text || "") + (ch ? (m.text ? " · " : "") + ch.name : "");
    var ok = m.kind === "evento" ? (p.begun ? "OK · Ver ahora" : "OK · Recordarme") : m.kind === "banner" ? "" : "OK · Entendido";
    $("msg-ok").textContent = ok;
    $("msg-ok").hidden = !ok;
    // The picture, on cards and full screen; the banner is a line of text. If it does not load, the message shows without.
    var img = $("msg-img");
    img.hidden = !m.image || size === "line";
    img.onerror = function () { img.hidden = true; };
    if (!img.hidden) img.src = m.image;
    else img.removeAttribute("src");
    el.hidden = false;
    // The remote starts on OK; left and right move between OK and Atrás, and OK presses the one in focus.
    if (m.kind !== "banner") (ok ? $("msg-ok") : $("msg-close")).focus();
    clearTimeout(msgs.timer);
    if (m.kind === "banner") msgs.timer = setTimeout(function () { closeMessage(false); }, (m.seconds || 10) * 1000);
  }
  // placeOf gives the classes of where the operator put a banner or a reminder: a row (top, middle, bottom) and a
  // column (left, middle, right); none for the kind's own place.
  function placeOf(m) {
    var pos = (m.kind === "banner" || m.kind === "recordatorio") && m.position;
    if (!pos) return "";
    var v = pos.indexOf("arriba") === 0 ? "v-top" : pos.indexOf("abajo") === 0 ? "v-bot" : "v-mid";
    var h = /izquierda$/.test(pos) ? "h-left" : /derecha$/.test(pos) ? "h-right" : "h-mid";
    return " placed " + v + " " + h;
  }

  // closeMessage hides the message; closed by a key it counts as closed.
  function closeMessage(byKey) {
    if (!msgs.on) return;
    if (byKey) msgCount(msgs.on.m, "cerrado");
    clearTimeout(msgs.timer);
    $("msg").hidden = true;
    if ($("msg").contains(document.activeElement)) document.activeElement.blur();
    msgs.on = null;
  }

  function messageOK() {
    var p = msgs.on;
    if (!p) return;
    var m = p.m;
    if (m.kind === "evento" && p.begun) {
      msgCount(m, "ver");
      closeMessage(false);
      var i = msgChannel(m);
      if (i >= 0) tune(i);
      return;
    }
    if (m.kind === "evento") {
      var r = msgReminders();
      if (r.indexOf(m.id) < 0) r.push(m.id);
      localStorage.setItem(KEY_MSG_REMIND, JSON.stringify(r.slice(-20)));
      msgCount(m, "cerrado");
      $("msg-kicker").textContent = "Listo: le avisamos a las " + hhmm(m.eventAt);
      $("msg-ok").hidden = true;
      clearTimeout(msgs.timer);
      msgs.timer = setTimeout(function () { closeMessage(false); }, 2500);
      return;
    }
    closeMessage(true);
  }
  $("msg-ok").addEventListener("click", messageOK);
  $("msg-close").addEventListener("click", function () { closeMessage(true); });

  // Every 20 s, a message that is due comes up if the screen is quiet; the list is asked again every 5 minutes, and
  // at once when the live events say it changed.
  function messageNow() {
    if (!quietNow()) return;
    var p = nextMessage();
    if (p) showMessage(p);
    msgs.booted = true;
  }
  setInterval(messageNow, 20000);

  // A newer app on the server: reload once nobody has touched the remote for two minutes and nothing is open on the
  // screen (the channel comes back by itself, as at switch-on), or at once if the screen is on an error.
  setInterval(function () {
    if (!state.newBuild) return;
    var idle = Date.now() - (state.lastKey || 0) > 120000;
    if ((idle && quietNow()) || (idle && state.view === "notice")) location.reload();
  }, 15000);
  setInterval(loadMessages, 5 * 60 * 1000);

  // ---- live events ----

  // The lineup names a stream (Server-Sent Events) where Nodo says, within seconds, that something of this TV
  // changed: "mensajes" brings the messages again and shows one that is due; "estado" reads the lineup, which
  // brings the config and the account with it (kids mode, a payment reminder). The polls stay as they were, so a
  // TV whose stream breaks (a proxy, a network that cuts long connections) only hears it a little later.
  var live = { src: null, url: "", wait: 0 };
  function listen(url) {
    if (!window.EventSource || !url || url === live.url) return;
    if (live.src) live.src.close();
    live.url = url;
    var src = new EventSource(url);
    live.src = src;
    src.addEventListener("mensajes", function () {
      loadMessages().then(function () { setTimeout(messageNow, 1500); });
    });
    src.addEventListener("estado", function () { loadLineup(false); });
    src.onerror = function () {
      // Closed for good (an expired ticket answers 401): the next lineup brings a fresh address.
      if (src.readyState !== 2) return;
      live.url = "";
      clearTimeout(live.wait);
      live.wait = setTimeout(function () { loadLineup(false); }, 15000);
    };
  }

  // ---- playing ----

  // hlsURL is the channel's HLS address, asking for the audio language chosen for it (Nodo then sends only that
  // audio, so every player plays it).
  function hlsURL(ch) {
    var url = "";
    for (var i = 0; i < ch.deliveries.length; i++) if (ch.deliveries[i].type === "hls") url = ch.deliveries[i].url;
    var lang = audioOf(ch);
    if (url && lang && ch.audio && ch.audio.length > 1 && ch.audio[0] !== lang) url += (url.indexOf("?") < 0 ? "?" : "&") + "audio=" + lang;
    return url;
  }

  // audioOf is the language the channel plays in: the one chosen for it, else the default one when it has it.
  function audioOf(ch) {
    var audio = ch.audio || [];
    var own = state.prefs.audioBy[ch.key];
    if (own && audio.indexOf(own) >= 0) return own;
    if (state.prefs.audio && audio.indexOf(state.prefs.audio) >= 0) return state.prefs.audio;
    return audio[0] || "";
  }

  // stop ends the picture; keepApp leaves running the channel Nodo Play for Windows just prepared for it.
  function stop(keepApp) {
    if (appPlayer() && !keepApp) window.nodoPlay.stop();
    if (state.hls) {
      state.hls.destroy();
      state.hls = null;
    }
    video.removeAttribute("src");
    video.load();
  }

  function tune(i) {
    if (!state.channels.length) return;
    i = (i + state.channels.length) % state.channels.length;
    // Kids mode plays only the kids' channels, whatever asked for another (a number, a reminder, the guide).
    if (kidsMode()) {
      var kl = kidsList();
      if (kl.length && kl.indexOf(i) < 0) i = kl[0];
    }
    if (state.current >= 0 && i !== state.current) state.prev = state.current;
    state.current = i;
    state.attempt++;
    state.failed = false;
    var attempt = state.attempt;
    var ch = state.channels[i];
    localStorage.setItem(KEY_LAST, ch.key);
    state.loading = true;
    state.tuneAt = Date.now();
    applyFit();
    if (state.view === "notice" || state.view === "kids" || state.view === "guide") show("");
    banner(ch, "Cargando…");
    loaderFor(ch, attempt);
    var url = hlsURL(ch);
    if (!url) {
      failed(ch, { title: "Este canal no se ve en este equipo", text: "Elija otro canal de la lista." });
      return;
    }
    // An Xtream server's channel opens directly: its playlist may be good for one request only.
    if (state.xc) { attach(url, ch, attempt); return; }
    // Ask first: a refused stream answers with the message to show (screens in use, account cut, expired URL).
    fetch(url, { cache: "no-store" }).then(function (r) {
      if (attempt !== state.attempt) return;
      if (r.status === 401) return lostAccess(ch); // the ticket expired: fresh URLs
      if (!r.ok) {
        stop(); // the channel before must not keep playing under the message
        return r.text().then(function (t) {
          var d = {};
          try { d = JSON.parse(t); } catch (e) { d = {}; }
          if (d.code === "cuenta_sin_acceso") return showAccount();
          if (r.status === 503 || r.status === 404) return noSignal(ch);
          failed(ch, { title: "No se pudo abrir " + ch.name, text: d.mensaje || "El servidor no dejó abrir el canal.", retry: true,
            kind: d.code === "pantallas_ocupadas" ? "screens" : "signal" });
        });
      }
      attach(url, ch, attempt);
    }).catch(function () {
      if (attempt === state.attempt) offline("", function () { tune(state.current); });
    });
  }

  // retune opens the channel again after a short pause; after three tries in a row it shows "sin señal".
  // lostAccess: the channel's address answered 401. Its ticket may be old, so the lineup is read again (fresh addresses,
  // or the screen for a line that lost its access). Once in 15 s at most: a server that keeps answering 401 with a
  // lineup that loads would otherwise be asked a hundred times a second.
  function lostAccess(ch) {
    stop();
    if (Date.now() - (state.reauthAt || 0) < 15000) {
      noSignal(ch);
      return;
    }
    state.reauthAt = Date.now();
    state.etag = "";
    loadLineup(true);
  }

  function retune(ch, attempt) {
    state.net.recoveries++;
    state.retunes = (state.retuneOf === ch.key ? state.retunes || 0 : 0) + 1;
    state.retuneOf = ch.key;
    if (state.retunes > 3) {
      state.retunes = 0;
      noSignal(ch);
      return;
    }
    setTimeout(function () {
      if (attempt === state.attempt) tune(state.current);
    }, 1500);
  }

  // ---- network test and report ----

  function mbps(v) {
    return (v >= 100 ? Math.round(v) : v.toFixed(1).replace(".", ",")) + " Mbps";
  }
  function probe(path) {
    var h = {};
    if (state.token) h.Authorization = "Bearer " + state.token;
    return fetch(API + path, { headers: h, cache: "no-store" });
  }

  // netTest measures the link to Nodo: a few round trips and a download (1 MB, or 8 MB when the first is too quick to
  // time well). A shaky or slow link makes the next channel open with the larger cushion.
  // progress, when given, follows the test live: ping(times) after each round trip, down(bytes, total, sec) while
  // downloading (where the TV can read a download as it arrives) and phase(name) as each part starts.
  function netTest(progress) {
    if (state.netBusy) return Promise.reject(new Error("busy"));
    state.netBusy = true;
    var pr = progress || {};
    var times = [];
    var ping = function (n) {
      if (!n) return Promise.resolve();
      var t0 = performance.now();
      return probe("/prueba").then(function () {
        times.push(performance.now() - t0);
        if (pr.ping) pr.ping(times);
        return ping(n - 1);
      });
    };
    var TEST_SEC = 3, cum = { bytes: 0, sec: 0 };
    var down = function (kb) {
      var t0 = performance.now(), total = kb * 1024;
      return probe("/prueba?kb=" + kb).then(function (r) {
        if (!r.ok) throw new Error("prueba " + r.status);
        if (!r.body || !r.body.getReader) return r.arrayBuffer().then(function (b) { return b.byteLength; });
        var reader = r.body.getReader(), got = 0;
        var pump = function () {
          return reader.read().then(function (c) {
            if (c.done) return got;
            got += c.value.byteLength;
            if (pr.down) pr.down(cum.bytes + got, cum.sec + (performance.now() - t0) / 1000, TEST_SEC);
            return pump();
          });
        };
        return pump();
      }).then(function (bytes) {
        var x = { bytes: bytes, sec: (performance.now() - t0) / 1000 };
        cum.bytes += x.bytes;
        cum.sec += x.sec;
        if (pr.down) pr.down(cum.bytes, cum.sec, TEST_SEC);
        return x;
      });
    };
    // The download goes on for about TEST_SEC seconds (8 pieces at most, 64 MB on a fast link): a short burst
    // measures the start of a connection more than its speed.
    var downFor = function (kb, n) {
      return down(kb).then(function (x) {
        if (cum.sec >= TEST_SEC || n >= 8) return cum;
        return downFor(x.sec < 0.4 ? 8192 : 1024, n + 1);
      });
    };
    if (pr.phase) pr.phase("rtt");
    return ping(9).then(function () {
      if (pr.phase) pr.phase("down");
      return downFor(1024, 1);
    }).then(function (x) {
      times.shift(); // the first one also opens the connection
      var sorted = times.slice().sort(function (a, b) { return a - b; });
      var jit = 0;
      for (var i = 1; i < times.length; i++) jit += Math.abs(times[i] - times[i - 1]);
      var res = { downMbps: x.bytes * 8 / Math.max(x.sec, 0.001) / 1e6, rttMs: Math.round(sorted[Math.floor(sorted.length / 2)] || 0),
        jitterMs: Math.round(times.length > 1 ? jit / (times.length - 1) : 0) };
      state.net.test = res;
      state.netSteady = res.jitterMs > 40 || res.downMbps < 10 || state.stallsRecent >= 3;
      state.netBusy = false;
      sendNet();
      return res;
    }, function (e) {
      state.netBusy = false;
      throw e;
    });
  }

  // ---- the Prueba de red screen ----

  var NET_STEPS = [
    { key: "rtt", title: "Respuesta del servidor", text: "Cuánto tarda un mensaje en ir al servidor de canales y volver." },
    { key: "jitter", title: "Estabilidad", text: "Cuánto varía esa respuesta. Si varía mucho, la imagen puede cortarse." },
    { key: "down", title: "Velocidad de bajada", text: "Descargamos datos del servidor, como si fueran video." },
    { key: "watch", title: "Al ver TV", text: "Lo que midió este televisor desde que se encendió." },
  ];
  var HD_MBPS = 5; // what a channel in HD needs, with margin

  function openNet() {
    show("net");
    clock();
    runNet();
    $("net-again").focus();
  }

  function runNet() {
    if (state.netBusy) return;
    var nv = state.netView = { phase: "rtt", pings: [], bytes: 0, total: 0, sec: 0, res: null, failed: false };
    renderNet();
    netTest({
      phase: function (p) { nv.phase = p; renderNet(); },
      ping: function (times) { nv.pings = times.slice(); renderNet(); },
      down: function (bytes, sec, target) { nv.bytes = bytes; nv.sec = sec; nv.total = target; renderNet(); },
    }).then(function (res) {
      nv.res = res;
      nv.phase = "done";
    }, function () {
      nv.failed = true;
      nv.phase = "done";
    }).then(function () { if (state.view === "net") renderNet(); });
  }

  function msText(v) { return Math.round(v) + " ms"; }

  function netVerdict(r) {
    var n = state.net;
    var hours = Math.max(n.watchedMin / 60, 1);
    var hd = Math.floor(r.downMbps / HD_MBPS);
    var channels = hd > 10 ? "más de 10 canales" : hd === 1 ? "un canal" : hd + " canales";
    if (r.downMbps < 6 || r.jitterMs > 80 || n.stalls / hours > 6) {
      return { q: "bad", title: "Su red puede causar cortes",
        text: "Si el televisor está por Wi-Fi, acérquelo al router o conéctelo con cable. Si sigue igual, llame al operador y diga el código " + codeText() + "." };
    }
    if (r.downMbps < 15 || r.jitterMs > 30 || r.rttMs > 150) {
      return { q: "fair", title: "Su red funciona, con poco margen",
        text: r.jitterMs > 30 ? "La respuesta varía. Este televisor guarda más video de reserva para evitar cortes."
          : "La velocidad alcanza para " + channels + " en HD a la vez." };
    }
    return { q: "good", title: "Su red está lista para ver TV", text: "Alcanza para " + channels + " en HD a la vez, sin cortes." };
  }

  function codeText() {
    var c = state.code || "";
    return c.length === 8 ? c.slice(0, 4) + "-" + c.slice(4) : c;
  }

  // gaugeAt is where v Mbps sits on the dial, from 0 to 100: a log scale, so 5 and 500 both read well.
  function gaugeAt(v) { return Math.max(0, Math.min(100, Math.log(1 + v) / Math.log(1001) * 100)); }

  function renderNet() {
    var nv = state.netView;
    if (!nv || state.view !== "net") return;
    var order = ["rtt", "jitter", "down", "watch"];
    var phaseAt = nv.phase === "done" ? 4 : nv.phase === "down" ? 2 : 0;
    var live = nv.res ? nv.res.downMbps : nv.sec > 0 ? nv.bytes * 8 / nv.sec / 1e6 : 0;
    // The dial moves toward the speed measured so far (see moveGauge).
    var verdict = nv.res ? netVerdict(nv.res) : null;
    var tone = verdict ? (verdict.q === "good" ? " good" : verdict.q === "bad" ? " bad" : "") : "";
    $("gauge-arc").setAttribute("class", "gauge-arc" + tone);
    $("gauge-tip").setAttribute("class", "gauge-tip" + tone + (live ? "" : " idle"));
    moveGauge(live);
    var f = gaugeAt(HD_MBPS) / 100, ang = Math.PI * (1 - f);
    var mark = $("gauge-hd");
    mark.setAttribute("x1", String(100 + 68 * Math.cos(ang)));
    mark.setAttribute("y1", String(105 - 68 * Math.sin(ang)));
    mark.setAttribute("x2", String(100 + 92 * Math.cos(ang)));
    mark.setAttribute("y2", String(105 - 92 * Math.sin(ang)));
    $("gauge-hd-label").textContent = "▲ " + HD_MBPS + " Mbps: un canal HD";
    // The verdict.
    var vbox = $("net-verdict");
    if (nv.failed) {
      vbox.className = "verdict bad";
      $("net-verdict-title").textContent = "No se pudo completar la prueba";
      $("net-verdict-text").textContent = "Revise que el televisor siga conectado y pruebe otra vez.";
    } else if (verdict) {
      vbox.className = "verdict " + verdict.q;
      $("net-verdict-title").textContent = verdict.title;
      $("net-verdict-text").textContent = verdict.text;
    } else {
      vbox.className = "verdict wait";
      $("net-verdict-title").textContent = "Probando…";
      $("net-verdict-text").textContent = "Tarda unos segundos.";
    }
    // The steps.
    var box = $("net-steps");
    box.innerHTML = "";
    var pings = nv.pings.slice(1); // the first one also opens the connection
    var sorted = pings.slice().sort(function (a, b) { return a - b; });
    var median = sorted.length ? sorted[Math.floor(sorted.length / 2)] : 0;
    NET_STEPS.forEach(function (s, i) {
      var st = i < phaseAt ? "done" : i === phaseAt && nv.phase !== "done" ? "run" : "wait";
      if (s.key === "jitter" && phaseAt >= 2) st = "done";
      var big = "", small = "", extra = null;
      if (s.key === "rtt") {
        if (pings.length) { big = msText(nv.res ? nv.res.rttMs : median); small = pings.length + " de 8 mediciones"; }
        if (nv.res) small = "mediana de 8 mediciones";
        if (nv.res && nv.res.rttMs > 150) st = "warn";
        extra = el("div", "bars");
        var top = Math.max(20, sorted.length ? sorted[sorted.length - 1] : 20);
        pings.forEach(function (ms) {
          var b = el("i", ms > 150 ? "slow" : "");
          b.style.height = Math.max(12, Math.min(100, ms / top * 100)) + "%";
          extra.appendChild(b);
        });
      } else if (s.key === "jitter") {
        if (nv.res) {
          big = nv.res.jitterMs + " ms";
          small = nv.res.jitterMs <= 10 ? "muy estable" : nv.res.jitterMs <= 30 ? "estable" : nv.res.jitterMs <= 80 ? "varía bastante" : "inestable";
          if (nv.res.jitterMs > 30) st = nv.res.jitterMs > 80 ? "bad" : "warn";
        }
      } else if (s.key === "down") {
        if (live) {
          big = mbps(live);
          small = (nv.bytes / 1048576).toFixed(1).replace(".", ",") + " MB en " + (nv.sec < 1 ? Math.max(1, Math.round(nv.sec * 1000)) + " ms" : nv.sec.toFixed(1).replace(".", ",") + " s");
          if (nv.res && nv.res.downMbps < 15) st = nv.res.downMbps < 6 ? "bad" : "warn";
        }
        if (st === "run" && nv.total) {
          extra = el("div", "nbar");
          var fill = el("i");
          fill.style.width = Math.min(100, nv.sec / nv.total * 100) + "%";
          extra.appendChild(fill);
        }
      } else if (s.key === "watch") {
        var n = state.net;
        if (n.opens) {
          big = "abre en " + (n.openSum / n.opens / 1000).toFixed(1).replace(".", ",") + " s";
          var parts = [n.stalls ? n.stalls + (n.stalls === 1 ? " corte" : " cortes") : "sin cortes"];
          if (n.segSec) parts.push("video a " + mbps(n.segBytes * 8 / n.segSec / 1e6));
          if (steadyNow()) parts.push("reserva mayor");
          small = parts.join(" · ");
          if (nv.phase === "done") st = n.stalls > 3 ? "warn" : "done";
        } else if (nv.phase === "done") {
          big = "Todavía sin datos";
          small = "aparecen al ver canales";
          st = "wait";
        }
      }
      if (!big) big = st === "run" ? "midiendo…" : "en espera";
      var row = el("div", "nstep " + st);
      row.appendChild(el("span", "ico", st === "done" ? "✓" : st === "warn" || st === "bad" ? "!" : String(i + 1)));
      var txt = el("div", "txt");
      txt.appendChild(el("b", "", s.title));
      txt.appendChild(el("span", "", s.text));
      row.appendChild(txt);
      var res = el("div", "res");
      res.appendChild(el("b", "", big));
      if (small) res.appendChild(el("span", "", small));
      if (extra && (extra.childNodes.length || extra.className === "nbar")) res.appendChild(extra);
      row.appendChild(res);
      box.appendChild(row);
    });
    var cfg = el("div", "net-config");
    cfg.appendChild(el("h2", "", "Cómo recibe los canales"));
    var grid = el("div", "net-config-grid");
    playFacts().forEach(function (f) {
      var d = el("div");
      d.appendChild(el("span", "", f[0]));
      d.appendChild(el("b", "", f[1]));
      grid.appendChild(d);
    });
    cfg.appendChild(grid);
    box.appendChild(cfg);
    $("net-again").disabled = state.netBusy;
  }

  // moveGauge eases the dial toward v: the number counts and the arc grows frame by frame, so the speed is seen
  // climbing even when the measurement itself is quick.
  var gauge = { shown: 0, target: 0, frame: 0 };
  function moveGauge(v) {
    gauge.target = v;
    if (!v) { gauge.shown = 0; drawGauge(0); return; }
    if (gauge.frame) return;
    var step = function () {
      var d = gauge.target - gauge.shown;
      gauge.shown = Math.abs(d) < Math.max(0.05, gauge.target * 0.002) ? gauge.target : gauge.shown + d * 0.09;
      drawGauge(gauge.shown);
      gauge.frame = gauge.shown === gauge.target || state.view !== "net" ? 0 : requestAnimationFrame(step);
    };
    gauge.frame = requestAnimationFrame(step);
  }

  function drawGauge(v) {
    var at = gaugeAt(v);
    $("gauge-arc").setAttribute("stroke-dashoffset", String(100 - at));
    var ang = Math.PI * (1 - at / 100);
    $("gauge-tip").setAttribute("cx", String(100 + 80 * Math.cos(ang)));
    $("gauge-tip").setAttribute("cy", String(105 - 80 * Math.sin(ang)));
    $("gauge-num").textContent = v ? (v >= 100 ? String(Math.round(v)) : v.toFixed(1).replace(".", ",")) : "—";
  }

  // How this TV receives the channels: what it plays, what the operator set for it, and the cushion it keeps.
  var DELIVERY_NAMES = { hls: "HLS", "http-ts": "HTTP-TS", multicast: "UDP multicast" };
  function playFacts() {
    var c = state.config || {};
    var set = DELIVERY_NAMES[c.delivery] || c.delivery || "HLS";
    if (c.fallback) set += " → " + (DELIVERY_NAMES[c.fallback] || c.fallback);
    var steady = steadyNow();
    return [
      ["Reproducción", appPlayer() ? "MPEG-TS por HTTP, preparado por la app en este equipo" : "HLS · segmentos de 4 s por HTTP"],
      ["Configurada por el operador", set + (c.delivery && c.delivery !== "hls" ? " (este equipo usa HLS)" : "")],
      ["Reserva de video", (steady ? "mayor, hasta 14 s" : "normal, hasta 8 s") + (state.prefs.buffer === "auto" ? " · automática" : "")],
      ["Conexión", c.link === "inalambrico" ? "inalámbrica" : "cable o fibra"],
      ["Reproductor", appPlayer() ? "el de la app de Windows (con FFmpeg)" : nativeHls() ? "el de la TV (HLS nativo)" : window.Hls && window.Hls.isSupported() ? "hls.js " + (window.Hls.version || "") : "el del sistema"],
    ];
  }

  $("net-again").addEventListener("click", runNet);
  $("net-back").addEventListener("click", function () { openSettings("Prueba de red"); });

  // sendNet tells Nodo the last numbers; the panel shows them in Equipos de TV.
  function sendNet() {
    if (!state.config) return;
    var n = state.net, tst = n.test || {};
    call("POST", "/equipo/red", { downMbps: tst.downMbps || 0, rttMs: tst.rttMs || 0, jitterMs: tst.jitterMs || 0,
      segMbps: n.segSec ? n.segBytes * 8 / n.segSec / 1e6 : 0, openMs: n.opens ? Math.round(n.openSum / n.opens) : 0, opens: n.opens,
      stalls: n.stalls, recoveries: n.recoveries, watchedMin: n.watchedMin, steady: steadyNow(),
      player: appPlayer() ? "app" : nativeHls() ? "nativo" : window.Hls && window.Hls.isSupported() ? "hlsjs" : "sistema" }).catch(function () {});
  }

  // scheduleNet starts the routine once a channel plays: a test a little later (not while the first picture loads),
  // then every six hours, and a report every ten minutes.
  function scheduleNet() {
    if (state.netScheduled || state.xc) return;
    state.netScheduled = true;
    setTimeout(function () { netTest().catch(function () {}); }, 8000);
    setInterval(function () { netTest().catch(function () {}); }, 6 * 3600 * 1000);
    setInterval(sendNet, 10 * 60 * 1000);
    setInterval(function () {
      if (!video.paused && video.readyState >= 3) state.net.watchedMin++;
      state.stallsRecent = 0; // the window for "three stops" is a minute
    }, 60000);
  }

  // ---- the account from Ajustes, and signing this TV out ----

  function showStatement() {
    statement().then(function (a) { showPay(a, "account"); }, function () { showPay({ unavailable: true }, "account"); });
  }

  // signOut asks twice (the second OK, within a few seconds, confirms), then the TV goes back to its code, free for
  // another account.
  function disarmLogout() {
    clearTimeout(state.logoutTimer);
    state.logoutArmed = false;
    $("pay-logout").textContent = "Cerrar sesión en esta TV";
  }

  function signOut() {
    if (!state.logoutArmed) {
      state.logoutArmed = true;
      $("pay-logout").textContent = "¿Seguro? Pulse OK otra vez";
      state.logoutTimer = setTimeout(disarmLogout, 6000);
      return;
    }
    disarmLogout();
    call("DELETE", "/equipo/acceso").then(function (r) {
      if (r.status !== 200) throw problemOf(r, "No se pudo cerrar la sesión.");
      stop();
      state.channels = [];
      state.current = -1;
      state.config = null;
      state.account = null;
      state.etag = "";
      localStorage.removeItem(KEY_LAST);
      show("");
      onStatus(r.data);
    }).catch(function (e) {
      showNotice({ title: "No se pudo cerrar la sesión", text: e.message || "Pruebe de nuevo en un momento.", retry: function () { show(""); showStatement(); } });
    });
  }

  $("pay-logout").addEventListener("click", signOut);

  // hlsOptions sets the cushion against micro-cuts. The player plays some seconds behind live and keeps loading
  // ahead: a short network hiccup empties the cushion instead of freezing the picture. On a wireless link, or when
  // the viewer asks for "Más estable", it plays further back and insists more on a segment that is slow or fails.
  // Nodo's playlist covers 24 s, so that is the most it can be.
  function steadyNow() {
    var pref = state.prefs.buffer;
    if (pref === "more") return true;
    if (pref === "normal") return false;
    return Boolean((state.config && state.config.link === "inalambrico") || state.netSteady);
  }

  // nativeHls: LG webOS plays the channel with the TV's own HLS player. There hls.js repackages the picture in
  // JavaScript before the TV decodes it, and a 2020 LG (webOS 5) showed a match striped now and then, while its own
  // player showed the same channel clean (a modulator and an Android TV on the same signal were clean too).
  // ?player=hlsjs in the address brings hls.js back, to compare.
  function nativeHls() {
    if (/[?&]player=hlsjs\b/.test(location.search)) return false;
    return kind === "webos" && !!video.canPlayType("application/vnd.apple.mpegurl");
  }

  // appPlayer: Nodo Play for Windows. Its FFmpeg takes the whole channel (every audio, AC3 and MP2 too), keeps the
  // picture and turns the sound into AAC, and serves it at /play/ on this same page's address; hls.js plays that.
  function appPlayer() {
    return kind === "windows" && !!window.nodoPlay && typeof window.nodoPlay.open === "function";
  }
  // The app opens the server through an address on this computer: Ajustes shows the server's own.
  var appServer = "";
  if (appPlayer() && window.nodoPlay.base) {
    window.nodoPlay.base(location.origin).then(function (b) { appServer = String(b || "").replace(/^https?:\/\//, ""); }, function () {});
  }

  function hlsOptions(local) {
    var steady = steadyNow();
    // The app's copy is on this computer: a short cushion is enough, and the picture is closer to live.
    if (local) return { enableWorker: true, lowLatencyMode: false, backBufferLength: 10, enableCEA708Captions: true, renderTextTracksNatively: true,
      liveSyncDuration: steady ? 4 : 2.5, liveMaxLatencyDuration: steady ? 10 : 7, maxBufferLength: 12 };
    var retry = { maxNumRetry: steady ? 6 : 4, retryDelayMs: 500, maxRetryDelayMs: 4000 };
    return {
      enableWorker: false, lowLatencyMode: false, backBufferLength: 30, enableCEA708Captions: true, renderTextTracksNatively: true,
      // In seconds: Nodo's segments are short (about one picture group) and its playlist covers 24 s.
      liveSyncDuration: steady ? 14 : 8,
      liveMaxLatencyDuration: steady ? 22 : 16,
      maxBufferLength: 30,
      fragLoadPolicy: { "default": { maxTimeToFirstByteMs: steady ? 12000 : 8000, maxLoadTimeMs: steady ? 30000 : 20000,
        timeoutRetry: retry, errorRetry: retry } }
    };
  }

  function attach(url, ch, attempt) {
    var local = url.indexOf("/play/") === 0;
    if (appPlayer() && !local && !ch.noApp) {
      stop();
      state.attached = attempt;
      var hevc = !!(window.MediaSource && MediaSource.isTypeSupported('video/mp4; codecs="hvc1.1.6.L120.90"'));
      // Full addresses: the relay of another server (/tv/xc/…) gives paths.
      var ds = (ch.deliveries || []).map(function (d) { return { type: d.type, url: new URL(d.url, location.href).href }; });
      window.nodoPlay.open({ deliveries: ds, audio: audioOf(ch), hevc: hevc }).then(function (r) {
        if (attempt === state.attempt) attach(r.url, ch, attempt);
      }, function () {
        // An address the app does not open (another server's line): the window plays it itself, as a browser does.
        ch.noApp = true;
        if (attempt === state.attempt) attach(url, ch, attempt);
      });
      return;
    }
    stop(local);
    state.attached = attempt;
    if (window.Hls && window.Hls.isSupported() && !nativeHls()) {
      var hls = new window.Hls(hlsOptions(local));
      state.hls = hls;
      var recoveries = 0;
      hls.on(window.Hls.Events.FRAG_LOADED, function (_, d) {
        var s = d.frag && d.frag.stats;
        if (!s || !s.loaded || !s.loading) return;
        var sec = (s.loading.end - s.loading.start) / 1000;
        if (sec > 0) { state.net.segBytes += s.loaded; state.net.segSec += sec; }
      });
      hls.on(window.Hls.Events.ERROR, function (_, data) {
        if (data.details === "bufferStalledError" && attempt === state.attempt && !state.loading) {
          state.net.stalls++;
          // Three stops on a channel that was playing: the next channel opens with the larger cushion.
          if (++state.stallsRecent >= 3) state.netSteady = true;
        }
        if (!data.fatal || attempt !== state.attempt) return;
        if (data.type === window.Hls.ErrorTypes.MEDIA_ERROR) {
          // Twice at most: a channel that was still starting can leave a piece hls.js never gets past, and
          // recovering forever asks for that same piece thousands of times. Then tune again from scratch.
          if (++recoveries <= 2) {
            hls.recoverMediaError();
            return;
          }
          stop();
          retune(ch, attempt);
          return;
        }
        var code = data.response && data.response.code;
        if (code === 401) {
          lostAccess(ch);
          return;
        }
        stop();
        noSignal(ch);
      });
      hls.loadSource(url);
      hls.attachMedia(video);
      // Watchdog: now and then a player started right as the channel comes up never gets a picture while it keeps
      // loading (thousands of requests for the same piece). A fresh player gets it at once.
      setTimeout(function () {
        if (attempt === state.attempt && state.loading && state.hls === hls && video.readyState < 2) {
          stop();
          retune(ch, attempt);
        }
      }, 12000);
    } else if (video.canPlayType("application/vnd.apple.mpegurl")) {
      video.src = url; // Safari and the TVs play HLS themselves
      // The same watchdog as with hls.js: no picture in 12 s opens the channel again (errors: the "error" listener).
      setTimeout(function () {
        if (attempt === state.attempt && state.loading && !state.hls && video.readyState < 2) {
          stop();
          retune(ch, attempt);
        }
      }, 12000);
    } else {
      failed(ch, { title: "Este navegador no reproduce el canal", text: "Abra Nodo Play en otro navegador, o en la app de su TV." });
      return;
    }
    // A channel nobody was watching starts about one segment behind live: quick, with a small cushion. On a link
    // that needs more (wireless, or "Más estable") the picture waits until a few seconds are saved, at most 5 s.
    if (state.hls && steadyNow()) {
      var t0 = Date.now();
      var gate = function () {
        if (state.attached !== attempt) return;
        var b = video.buffered;
        var ahead = b.length ? b.end(b.length - 1) - video.currentTime : 0;
        if (ahead >= 3 || Date.now() - t0 > 5000) playNow();
        else setTimeout(gate, 200);
      };
      gate();
      return;
    }
    playNow();
  }

  function playNow() {
    var p = video.play();
    if (p && p.catch) {
      p.catch(function () {
        // Autoplay with sound is blocked until the viewer touches the page: start muted, sound on the first key.
        video.muted = true;
        video.play().catch(function () {});
      });
    }
  }

  // The picture is moving: the channel is on (some players never send "playing" after a source change).
  function shown() {
    var ch = state.channels[state.current];
    if (state.loading && ch && state.attached === state.attempt && !video.paused && video.readyState >= 3) {
      state.loading = false;
      state.retunes = 0;
      if (state.tuneAt) {
        state.net.opens++;
        state.net.openSum += Date.now() - state.tuneAt;
        state.tuneAt = 0;
      }
      scheduleNet();
      banner(ch, "");
    }
    if (!state.loading) hideLoader();
  }
  video.addEventListener("playing", shown);
  video.addEventListener("timeupdate", shown);

  // The TV's own player (no hls.js): a failed channel opens again, and its stops count like hls.js's for the report.
  video.addEventListener("error", function () {
    var ch = state.channels[state.current];
    if (state.hls || !video.getAttribute("src") || !ch || state.attached !== state.attempt) return;
    var attempt = state.attempt;
    stop();
    retune(ch, attempt); // tune asks the playlist first, so a lost access (401) is read there
  });
  video.addEventListener("waiting", function () {
    if (state.hls || state.loading || !video.getAttribute("src")) return;
    state.net.stalls++;
    if (++state.stallsRecent >= 3) state.netSteady = true;
  });

  // ---- subtitles: the captions that come inside the picture (CEA-608/708) ----

  function captionTracks() {
    var out = [];
    for (var i = 0; i < video.textTracks.length; i++) {
      var tr = video.textTracks[i];
      if (tr.kind === "captions" || tr.kind === "subtitles") out.push(tr);
    }
    return out;
  }
  function applySubs() {
    var tracks = captionTracks();
    tracks.forEach(function (tr, i) { tr.mode = state.prefs.subs && i === 0 ? "showing" : "hidden"; });
    document.body.classList.toggle("subs-big", state.prefs.subSize === "big");
    var ch = state.channels[state.current];
    if (ch && !$("banner").hidden) bannerTags(ch);
  }
  if (video.textTracks && video.textTracks.addEventListener) video.textTracks.addEventListener("addtrack", applySubs);

  // Sin señal: nothing to do, we keep trying; meanwhile another channel.
  function noSignal(ch) {
    failed(ch, {
      title: "Este canal vuelve en un momento",
      text: "No hay que hacer nada: lo seguimos intentando solos.\nMientras tanto, puede ver otro canal.",
      retry: true,
      auto: true,
    });
  }

  function failed(ch, o) {
    state.failed = true;
    state.loading = false;
    hideLoader();
    var other = alternative();
    var actions = [];
    if (other >= 0) actions.push({ label: "Ver " + state.channels[other].name, primary: true, ch: state.channels[other], run: function () { tune(other); } });
    else if (o.retry) actions.push({ label: "Reintentar", primary: true, run: function () { tune(state.current); } });
    if (state.channels.length > 1) actions.push({ label: "Elegir otro canal", run: function () { show(""); openList(); } });
    showNotice({
      kind: o.kind,
      title: o.title,
      text: o.text,
      actions: actions,
      code: "C" + ch.num,
      retry: o.auto ? function () { tune(state.current); } : null,
    });
  }

  // alternative is the channel to offer when this one fails: the one before, else the first other.
  function alternative() {
    if (state.prev >= 0 && state.prev !== state.current && state.prev < state.channels.length) return state.prev;
    for (var i = 0; i < state.channels.length; i++) if (i !== state.current) return i;
    return -1;
  }

  // ---- screens ----

  function el(tag, cls, text) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined) e.textContent = text;
    return e;
  }

  var SCREENS = ["boot", "login", "xtream", "notice", "pay", "guide", "kids", "kidsedit", "pin", "bed", "settings", "quick", "net", "radio"];
  function show(view) {
    if (state.view === "notice" && view !== "notice") clearRetry();
    if (state.view === "radio" && view !== "radio") stopRadio();
    state.view = view;
    SCREENS.forEach(function (s) { $(s).hidden = s !== view; });
    if (view) {
      hideLoader();
      $("banner").hidden = true;
      $("kids-banner").hidden = true;
      closeList();
    }
  }

  var retryState = { timer: 0, left: 0, run: null };
  function clearRetry() {
    clearInterval(retryState.timer);
    retryState.timer = 0;
    $("notice-retry").textContent = "";
    $("notice-bar").hidden = true;
  }

  // ---- Abriendo / recuperando ----

  // loaderFor shows the channel opening, once it takes longer than a quick zap; the longer it takes, the more it says.
  var loader = { timers: [], stallTimer: 0 };
  function clearLoaderTimers() {
    loader.timers.forEach(clearTimeout);
    loader.timers = [];
  }
  function loaderFor(ch, attempt) {
    hideLoader();
    var still = function () { return attempt === state.attempt && state.loading && !state.view; };
    var at = function (ms, run) { loader.timers.push(setTimeout(function () { if (still()) run(); }, ms)); };
    at(400, function () {
      var tile = logoTile(ch, "");
      tile.id = "loader-logo";
      $("loader-logo").parentNode.replaceChild(tile, $("loader-logo"));
      $("loader-name").textContent = ch.name;
      $("loader-state").textContent = "Abriendo el canal…";
      $("loader").className = "loader";
      $("loader").hidden = false;
      document.body.classList.add("tuning");
    });
    at(5000, function () {
      $("loader").className = "loader slow";
      $("loader-state").textContent = "Está tardando un poco más de lo normal…";
    });
    at(12000, function () {
      $("loader-state").textContent = state.channels.length > 1 ? "Seguimos intentando. Puede cambiar de canal con ▲ ▼" : "Seguimos intentando…";
    });
  }
  function hideLoader() {
    document.body.classList.remove("tuning");
    clearLoaderTimers();
    clearTimeout(loader.stallTimer);
    loader.stallTimer = 0;
    $("loader").hidden = true;
  }
  // The picture stopped while playing (the network hiccuped): after a moment, a small sign that it is coming back.
  video.addEventListener("waiting", function () {
    if (state.loading || state.view || loader.stallTimer) return;
    var attempt = state.attempt, at = video.currentTime;
    loader.stallTimer = setTimeout(function () {
      loader.stallTimer = 0;
      if (attempt !== state.attempt || state.loading || state.view || video.currentTime > at + 0.05) return;
      $("loader-name").textContent = "Recuperando la señal…";
      $("loader-state").textContent = "";
      $("loader").className = "loader stall";
      $("loader").hidden = false;
    }, 900);
  });
  video.addEventListener("timeupdate", function () {
    if (!state.loading && !$("loader").hidden && $("loader").className.indexOf("stall") >= 0) hideLoader();
  });

  // showNotice is the full screen of Sin señal and the other messages: what happened, what can be done, and a
  // countdown when it keeps trying alone.
  // A retry pressed by hand: the screen that comes back the same right after says it tried, so the press is seen.
  var noticeTry = { title: "", n: 0, at: 0 };
  function showNotice(o) {
    var kind = o.kind || "signal";
    var again = o.title === noticeTry.title && Date.now() - noticeTry.at < 30000;
    noticeTry.n = again ? noticeTry.n + 1 : 0;
    if (!again) noticeTry.title = "";
    var icons = document.querySelectorAll("#notice .notice-ico");
    for (var k = 0; k < icons.length; k++) {
      // An SVG has no hidden property: the attribute is what [hidden] in the CSS sees.
      if (icons[k].getAttribute("data-kind") === kind) icons[k].removeAttribute("hidden");
      else icons[k].setAttribute("hidden", "");
    }
    $("notice-title").textContent = o.title;
    $("notice-text").textContent = (o.text || "") + (again ? "\nTodavía sin respuesta (intento " + (noticeTry.n + 1) + ")." : "");
    var box = $("notice-actions");
    box.innerHTML = "";
    (o.actions || []).forEach(function (a) {
      var b = el("button", "btn " + (a.primary ? "primary" : "ghost"));
      b.type = "button";
      if (a.ch) b.appendChild(logoTile(a.ch, ""));
      b.appendChild(document.createTextNode(a.label));
      b.addEventListener("click", function () {
        if (a.label !== "Reintentar") { a.run(); return; }
        if (b.disabled) return;
        // Seen at once: the button says it is trying, and a moment later it tries.
        b.disabled = true;
        b.textContent = "Intentando…";
        clearRetry();
        $("notice-retry").textContent = "Intentando…";
        noticeTry.title = o.title;
        noticeTry.at = Date.now();
        setTimeout(function () { a.run(); }, 700);
      });
      box.appendChild(b);
    });
    if (o.changeServer && fromApp) {
      var c = el("button", "btn ghost", "Cambiar servidor");
      c.type = "button";
      c.addEventListener("click", function () { history.back(); });
      box.appendChild(c);
    }
    var help = "";
    if (state.support) help = "Si dura más de 10 minutos: llame al " + state.support + (o.code ? " y diga el código " + o.code : "");
    $("notice-help").textContent = help;
    show("notice");
    clearRetry();
    if (o.retry) {
      retryState.run = o.retry;
      retryState.left = o.quiet ? 60 : RETRY_SECONDS;
      var total = retryState.left;
      $("notice-bar").hidden = Boolean(o.quiet);
      var tick = function () {
        if (!o.quiet) {
          $("notice-retry").textContent = retryState.left > 0 ? "Lo intentamos de nuevo en " + retryState.left + " s" : "Intentando…";
          $("notice-bar-fill").style.width = Math.max(0, retryState.left / total * 100) + "%";
        }
        if (retryState.left-- <= 0) {
          clearRetry();
          retryState.run();
        }
      };
      tick();
      retryState.timer = setInterval(tick, 1000);
    }
    var first = box.querySelector("button");
    if (first) first.focus();
  }

  // ---- what the viewer sees over the picture ----

  function monogram(name) {
    var words = String(name || "?").trim().split(/\s+/);
    if (words.length === 1) {
      var m = /^([A-Za-zÀ-ÿ])[A-Za-zÀ-ÿ]*(\d*)$/.exec(words[0]);
      return (m ? m[1] + m[2] : words[0].slice(0, 3)).toUpperCase();
    }
    return words.map(function (w) { return /^\d+$/.test(w) ? w : w.charAt(0); }).join("").slice(0, 3).toUpperCase();
  }

  function colorOf(ch, palette) {
    var p = palette || PALETTE;
    var s = String(ch.key || ch.name), h = 0;
    for (var i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) >>> 0;
    return p[h % p.length];
  }

  // logoTile is the channel's logo on a light tile, or its initials on a tile of its own colour.
  // The logos are fetched ahead as soon as a lineup comes and stay held in memory, so zapping fast never shows a
  // channel without its logo: an <img> with an address already loaded draws at once. The browser keeps the files
  // between switch-ons (a gallery logo is cached for good; a changed one is a new address, fetched again).
  var logos = { held: {}, queue: [], busy: 0 };
  function keepLogos(channels) {
    var want = {};
    channels.forEach(function (c) {
      if (!c.logo) return;
      want[c.logo] = true;
      if (!logos.held[c.logo]) { logos.held[c.logo] = new Image(); logos.queue.push(c.logo); }
    });
    for (var u in logos.held) if (!want[u]) delete logos.held[u]; // a logo the operator changed lets the old one go
    pumpLogos();
  }
  function pumpLogos() {
    // Four at a time, so a long lineup does not hold back the channel that is starting.
    while (logos.busy < 4 && logos.queue.length) {
      var u = logos.queue.shift(), img = logos.held[u];
      if (!img) continue;
      logos.busy++;
      img.onload = img.onerror = function () { logos.busy--; pumpLogos(); };
      img.src = u;
    }
  }

  function logoTile(ch, cls, palette) {
    var base = "mono" + (cls ? " " + cls : "");
    var t = el("span", base);
    var initials = function () {
      t.className = base;
      t.textContent = monogram(ch.name);
      t.style.background = colorOf(ch, palette); // through the CSSOM: the page's CSP refuses style attributes
    };
    if (ch.logo) {
      t.className = base + " logo";
      var img = el("img");
      img.alt = "";
      img.onerror = initials;
      img.src = ch.logo;
      t.appendChild(img);
    } else {
      initials();
    }
    return t;
  }

  function hhmm(unix) {
    var d = new Date(unix * 1000);
    return ("0" + d.getHours()).slice(-2) + ":" + ("0" + d.getMinutes()).slice(-2);
  }

  function clock() {
    var t = hhmm(Date.now() / 1000);
    Array.prototype.forEach.call(document.querySelectorAll(".clock"), function (c) { c.textContent = t; });
  }
  clock();
  setInterval(function () {
    clock();
    var ch = state.channels[state.current];
    if (ch && !$("banner").hidden) fillGuide(ch);
  }, 15000);

  // ---- the guide: what each channel shows now and next ----

  function nowOf(key) {
    var g = state.guide[key];
    if (!g) return null;
    var t = Date.now() / 1000;
    // An ended programme gives way to the next one until the guide comes again.
    if (g.now && g.now.end && t > g.now.end && g.next && g.next.start && t >= g.next.start) return { now: g.next, next: null };
    return g;
  }

  function progress(p) {
    if (!p || !p.start || !(p.end > p.start)) return -1;
    return Math.max(0, Math.min(100, (Date.now() / 1000 - p.start) * 100 / (p.end - p.start)));
  }

  function loadGuide(force) {
    if (state.xc) return xcGuide(force);
    if (!force && Date.now() - state.guideAt < 60000) return;
    state.guideAt = Date.now();
    call("GET", "/guia").then(function (r) {
      if (r.status !== 200 || !r.data) return;
      var g = {};
      (r.data.channels || []).forEach(function (c) { g[c.key] = c; });
      state.guide = g;
      var ch = state.channels[state.current];
      if (ch && !$("banner").hidden) fillGuide(ch);
      if (!$("list").hidden) renderList();
      if (state.view === "guide") renderGuide();
      if (state.view === "kids") renderKids();
    }).catch(function () {});
  }

  function fillGuide(ch) {
    var g = nowOf(ch.key);
    $("banner").className = "banner" + (g && g.now ? "" : " bare");
    if (!g || !g.now) return;
    $("banner-now").textContent = g.now.title;
    $("banner-time").textContent = g.now.start && g.now.end ? hhmm(g.now.start) + " – " + hhmm(g.now.end) : "";
    var pct = progress(g.now);
    $("banner-bar").parentNode.hidden = pct < 0;
    if (pct >= 0) $("banner-bar").style.width = pct.toFixed(1) + "%";
    $("banner-next").textContent = g.next ? "Después: " + g.next.title + (g.next.start ? " · " + hhmm(g.next.start) : "") : "";
  }

  function banner(ch, note) {
    clearTimeout(state.bannerTimer);
    if (state.view) return;
    if (kidsMode()) {
      var logo = logoTile(ch, "round", KIDS_PALETTE);
      logo.id = "kids-logo";
      $("kids-banner").replaceChild(logo, $("kids-logo"));
      $("kids-name").textContent = ch.name;
      $("kids-banner").hidden = false;
    } else {
      $("banner-num").textContent = ch.num;
      var tile = logoTile(ch, "");
      tile.id = "banner-logo";
      $("banner").replaceChild(tile, $("banner-logo"));
      $("banner-name").textContent = ch.name;
      fillGuide(ch);
      loadGuide(false);
      $("banner-state").textContent = note || "";
      bannerTags(ch);
      clock();
      $("banner").hidden = false;
    }
    if (!note) state.bannerTimer = setTimeout(function () { $("banner").hidden = true; $("kids-banner").hidden = true; }, 5000);
  }

  // ---- the viewer's choices, kept on this TV ----

  function readPrefs() {
    var p = {};
    try { p = JSON.parse(localStorage.getItem(KEY_PREFS) || "{}") || {}; } catch (e) { p = {}; }
    var vol = typeof p.volume === "number" ? Math.max(0, Math.min(100, Math.round(p.volume / 10) * 10)) : 100;
    return { audio: p.audio || "", audioBy: p.audioBy || {}, subs: !!p.subs, subSize: p.subSize || "normal", start: p.start || "last",
      fit: ["auto", "16:9", "4:3", "zoom", "stretch"].indexOf(p.fit) >= 0 ? p.fit : "auto", buffer: p.buffer === "more" || p.buffer === "normal" ? p.buffer : "auto", fitBy: p.fitBy || {}, volume: vol, mute: !!p.mute };
  }
  function savePrefs() {
    localStorage.setItem(KEY_PREFS, JSON.stringify(state.prefs));
  }

  // ---- picture format and volume ----

  // The picture formats: Automático keeps the channel's shape with bars, 16:9 and 4:3 force a shape (for a channel
  // that sends the wrong one), Llenar fills the screen cutting the edges, Estirar fills it deforming the picture.
  var FITS = { auto: "Automático", "16:9": "16:9", "4:3": "4:3", zoom: "Llenar la pantalla", stretch: "Estirar" };
  var FIT_KEYS = ["auto", "16:9", "4:3", "zoom", "stretch"];
  var FIT_CLASS = { auto: "", "16:9": "fit-169", "4:3": "fit-43", zoom: "fit-zoom", stretch: "fit-stretch" };

  function fitOf(ch) {
    var f = ch && state.prefs.fitBy[ch.key];
    return FITS[f] ? f : state.prefs.fit;
  }
  function applyFit() {
    // An SD picture (576 lines or fewer) often carries the old caption data in its first lines, which flickers as a
    // dotted line at the top. A TV hides it with overscan; the sd class trims the same ~1 % off each edge.
    var sd = video.videoHeight > 0 && video.videoHeight <= 576;
    video.className = (FIT_CLASS[fitOf(state.channels[state.current])] || "") + (sd ? " sd" : "");
  }
  video.addEventListener("loadedmetadata", applyFit);
  video.addEventListener("resize", applyFit); // the size changes when another channel comes in

  // The app's own volume: on a TV the remote's volume still rules; this one is for a browser, a phone or a PC,
  // or to even out a channel that comes too loud.
  function applyVolume() {
    video.volume = state.prefs.volume / 100;
    if (state.prefs.mute) video.muted = true;
    else if (state.soundOK) video.muted = false;
    applyRadioVolume();
  }
  function changeVolume(step) {
    if (step === 0) state.prefs.mute = !state.prefs.mute;
    else {
      state.prefs.mute = false;
      state.prefs.volume = Math.max(0, Math.min(100, state.prefs.volume + step * 10));
    }
    savePrefs();
    applyVolume();
    showVolume();
  }
  function showVolume() {
    var off = state.prefs.mute || state.prefs.volume === 0;
    $("vol-icon").textContent = off ? "🔇" : "🔊";
    $("vol-num").textContent = state.prefs.mute ? "Silencio" : state.prefs.volume + " %";
    $("vol-fill").style.width = (state.prefs.mute ? 0 : state.prefs.volume) + "%";
    $("vol").hidden = false;
    clearTimeout(state.volTimer);
    state.volTimer = setTimeout(function () { $("vol").hidden = true; }, 2500);
  }
  function typing0(ev) {
    var tag = (ev.target && ev.target.tagName) || "";
    return tag === "INPUT" || tag === "TEXTAREA";
  }
  function volumeValues() {
    var v = [];
    for (var i = 0; i <= 100; i += 10) v.push(i);
    return v;
  }

  // bannerTags says the language playing when the channel has more than one, and whether subtitles are on.
  function bannerTags(ch) {
    var box = $("banner-tags");
    box.innerHTML = "";
    if (ch.audio && ch.audio.length > 1) box.appendChild(el("span", "tag", "Audio: " + langName(audioOf(ch))));
    if (state.prefs.subs && captionTracks().length) box.appendChild(el("span", "tag", "CC"));
  }

  // ---- favourites ----

  function readFavs() {
    var f = {};
    try { (JSON.parse(localStorage.getItem(KEY_FAV) || "[]") || []).forEach(function (k) { f[k] = true; }); } catch (e) { f = {}; }
    return f;
  }
  function toggleFav(ch) {
    if (state.favs[ch.key]) delete state.favs[ch.key];
    else state.favs[ch.key] = true;
    localStorage.setItem(KEY_FAV, JSON.stringify(Object.keys(state.favs)));
    renderList();
  }

  // ---- Canales: the strip at the bottom ----

  function categories() {
    var cats = [{ id: "fav", name: "★ Favoritos" }, { id: "", name: "Todos" }];
    ((state.lineup && state.lineup.categories) || []).forEach(function (c) {
      for (var i = 0; i < state.channels.length; i++) {
        if (String(state.channels[i].category) === String(c.id)) {
          cats.push({ id: String(c.id), name: c.name });
          return;
        }
      }
    });
    return cats;
  }

  function catIndex(cats) {
    for (var c = 0; c < cats.length; c++) if (cats[c].id === state.category) return c;
    return 0;
  }

  function visible() {
    var out = [];
    for (var i = 0; i < state.channels.length; i++) {
      var c = state.channels[i];
      if (state.category === "fav" ? state.favs[c.key] : !state.category || String(c.category) === state.category) out.push(i);
    }
    return out;
  }

  function renderList() {
    if ($("list").hidden) return;
    // Favoritos and Ajustes stay together on the left; Todos and the operator's categories scroll beside them.
    var pins = $("list-pins"), cbox = $("list-cats"), active = state.listRow === "cats" ? " active" : "";
    pins.innerHTML = cbox.innerHTML = "";
    pins.className = "cats pins" + active;
    cbox.className = "cats" + active;
    var cats = categories();
    var focus = state.gearFocus ? -1 : catIndex(cats);
    cats.forEach(function (c, k) {
      var b = el("button", (c.id === state.category ? "on" : "") + (k === focus ? " focus" : ""), c.name);
      b.type = "button";
      b.addEventListener("click", function () { pickCategory(c.id); });
      (k === 0 ? pins : cbox).appendChild(b);
    });
    var gear = el("button", "act" + (focus === -1 ? " focus" : ""), "Ajustes");
    gear.type = "button";
    gear.addEventListener("click", function () { closeList(true); openSettings(); });
    pins.appendChild(gear);
    $("tiles-prev").hidden = $("tiles-next").hidden = true;
    // After the browser lays the row out (and old TVs get their gaps) and before it paints: keep the focused
    // category in sight and show a chevron on each side that has more.
    requestAnimationFrame(function () { fitCats(focus - 1); });

    var idx = visible();
    if (state.listSel >= idx.length) state.listSel = Math.max(0, idx.length - 1);
    var box = $("list-tiles");
    box.innerHTML = "";
    box.className = "tiles" + (state.listRow === "tiles" ? " active" : "");
    if (!idx.length) {
      box.appendChild(el("div", "empty", state.category === "fav" ? "Todavía no hay favoritos: mantenga OK sobre un canal para guardarlo aquí." : "No hay canales en esta categoría."));
      return;
    }
    var from = Math.max(0, Math.min(state.listSel - 2, idx.length - TILES));
    $("tiles-prev").hidden = from === 0;
    $("tiles-next").hidden = from + TILES >= idx.length;
    idx.slice(from, from + TILES).forEach(function (i, k) {
      var c = state.channels[i];
      var t = el("button", "tile" + (i === state.current ? " on" : "") + (from + k === state.listSel ? " sel" : ""));
      t.type = "button";
      t.setAttribute("aria-label", "Canal " + c.num + ", " + c.name);
      if (state.favs[c.key]) t.appendChild(el("span", "fav", "★"));
      t.appendChild(logoTile(c, ""));
      var label = el("span", "label");
      label.appendChild(el("b", "", String(c.num)));
      label.appendChild(document.createTextNode(" " + c.name));
      t.appendChild(label);
      var g = nowOf(c.key);
      if (g && g.now) t.appendChild(el("span", "sub", g.now.title));
      t.addEventListener("click", function () { closeList(true); tune(i); });
      t.addEventListener("contextmenu", function (ev) { ev.preventDefault(); toggleFav(c); });
      box.appendChild(t);
    });
  }

  // fitCats scrolls the categories so the focused one shows whole, and tells with a chevron which sides hide more.
  // focus is the index among the scrolling categories (-1 or less: the focus is on Favoritos or Ajustes).
  function fitCats(focus) {
    var box = $("list-cats"), b = focus >= 0 ? box.children[focus] : null;
    if ($("list").hidden) return;
    // Room for the 3 rem fade, so the focused category never sits in it.
    var w = box.clientWidth, pad = 3.25 * parseFloat(getComputedStyle(document.documentElement).fontSize), at = state.catScroll || 0;
    if (b) {
      var left = b.offsetLeft - box.offsetLeft, right = left + b.offsetWidth;
      if (left - pad < at) at = left - pad;
      else if (right + pad > at + w) at = right + pad - w;
    }
    at = Math.max(0, Math.min(at, box.scrollWidth - w));
    box.scrollLeft = at;
    state.catScroll = at;
    var l = at > 1, r = at + w < box.scrollWidth - 1;
    $("cats-prev").hidden = !l;
    $("cats-next").hidden = !r;
    box.className = box.className.replace(/ more-[lr]/g, "") + (l ? " more-l" : "") + (r ? " more-r" : "");
  }

  // A chevron clicked (mouse or touch) moves its row: a category like ◀ ▶, the channels a page at a time (CH− CH+).
  [["cats-prev", "cats", 37], ["cats-next", "cats", 39], ["tiles-prev", "tiles", 33], ["tiles-next", "tiles", 34]].forEach(function (m) {
    $(m[0]).addEventListener("click", function () {
      state.listRow = m[1];
      listKey({ preventDefault: function () {}, repeat: false }, m[2]);
    });
  });

  function pickCategory(id) {
    state.category = id;
    var at = visible().indexOf(state.current);
    state.listSel = at >= 0 ? at : 0;
    renderList();
  }

  function openList() {
    if (kidsMode()) { showKids(); return; } // kids mode has its own tiles, never the whole list
    if (!state.channels.length) return;
    var idx = visible();
    if (state.category && idx.indexOf(state.current) < 0) {
      state.category = "";
      idx = visible();
    }
    state.listSel = Math.max(0, idx.indexOf(state.current));
    state.listRow = "tiles";
    state.gearFocus = false;
    $("banner").hidden = true;
    $("list").hidden = false;
    var ch = state.channels[state.current];
    if (ch && !state.failed) {
      $("chip-num").textContent = ch.num;
      $("chip-name").textContent = ch.name + " · sigue sonando de fondo";
      $("chip").hidden = false;
    }
    renderList();
    loadGuide(false);
  }
  // closeList closes the strip; when the channel had failed and the viewer picked nothing, it tries it again.
  function closeList(picked) {
    var wasOpen = !$("list").hidden;
    $("list").hidden = true;
    $("chip").hidden = true;
    clearTimeout(okState.timer);
    okState.timer = 0;
    if (wasOpen && !picked && state.failed && !state.view) tune(state.current);
  }
  // With a mouse, moving it shows a bar with the three doors the remote has.
  var mouseTimer = 0;
  document.addEventListener("mousemove", function () {
    if (state.view && state.view !== "guide" && state.view !== "radio") return;
    // In kids mode the bar has only the kids' tiles and, for the grown-ups, the way out (with the PIN).
    var kids = kidsMode();
    ["mb-list", "mb-guide", "mb-opts", "mb-settings"].forEach(function (id) { $(id).hidden = kids; });
    $("mb-radio").hidden = kids || !hasRadio();
    $("mb-kids").hidden = !kids;
    $("mb-kidsexit").hidden = !kids;
    $("mousebar").hidden = false;
    clearTimeout(mouseTimer);
    mouseTimer = setTimeout(function () { $("mousebar").hidden = true; }, 3000);
  });
  $("mb-list").addEventListener("click", function () {
    if (state.view) show("");
    if ($("list").hidden) openList(); else closeList();
  });
  $("mb-guide").addEventListener("click", function () { closeList(true); if (state.view === "guide") show(""); else openGuide(); });
  $("mb-settings").addEventListener("click", function () { closeList(true); openSettings(); });
  $("mb-opts").addEventListener("click", function () { if (state.view === "quick") closeQuick(); else { show(""); openQuick(); } });
  $("mb-kids").addEventListener("click", function () { showKids(); });
  $("mb-kidsexit").addEventListener("click", function () { askLeaveKids(); });
  $("kids-exit").addEventListener("click", function () { askLeaveKids(); });
  $("pin-cancel").addEventListener("click", function () { cancelPin(); });
  video.addEventListener("click", function () {
    if (!state.view && $("list").hidden) openList();
  });

  // ---- Ajustes ----

  function lineupLanguages() {
    var out = [];
    state.channels.forEach(function (c) {
      (c.audio || []).forEach(function (l) { if (out.indexOf(l) < 0 && l !== "und") out.push(l); });
    });
    return out;
  }

  function settingRows() {
    var ch = state.channels[state.current];
    var rows = [];
    var retune = function () { if (state.current >= 0) tune(state.current); };
    var langs = lineupLanguages();
    if (langs.length > 1) {
      rows.push({ label: "Idioma del audio", values: [""].concat(langs), get: function () { return state.prefs.audio; },
        set: function (v) { state.prefs.audio = v; }, show: function (v) { return v ? langName(v) : "Como venga el canal"; }, apply: retune });
    }
    if (ch && ch.audio && ch.audio.length > 1) {
      rows.push({ label: "Audio de " + ch.name, values: [""].concat(ch.audio), get: function () { return state.prefs.audioBy[ch.key] || ""; },
        set: function (v) { if (v) state.prefs.audioBy[ch.key] = v; else delete state.prefs.audioBy[ch.key]; },
        show: function (v) { return v ? langName(v) : "Como el predeterminado"; }, apply: retune });
    }
    rows.push({ label: "Subtítulos", values: [false, true], get: function () { return state.prefs.subs; }, set: function (v) { state.prefs.subs = v; },
      show: function (v) { return v ? "Encendidos" : "Apagados"; }, apply: applySubs });
    rows.push({ label: "Formato de pantalla", values: FIT_KEYS, get: function () { return state.prefs.fit; }, set: function (v) { state.prefs.fit = v; },
      show: function (v) { return FITS[v]; }, apply: applyFit });
    rows.push({ label: "Volumen", values: volumeValues(), get: function () { return state.prefs.volume; },
      set: function (v) { state.prefs.volume = v; state.prefs.mute = false; }, show: function (v) { return v + " %"; }, apply: applyVolume });
    rows.push({ label: "Estabilidad del video", values: ["auto", "normal", "more"], get: function () { return state.prefs.buffer; },
      set: function (v) { state.prefs.buffer = v; },
      show: function (v) {
        if (v === "more") return "Más estable · unos segundos más atrás";
        if (v === "normal") return "Normal";
        return steadyNow() ? "Automática · ahora más estable" : "Automática · ahora normal";
      }, apply: retune });
    rows.push({ label: "Tamaño de los subtítulos", values: ["normal", "big"], get: function () { return state.prefs.subSize; },
      set: function (v) { state.prefs.subSize = v; }, show: function (v) { return v === "big" ? "Grande" : "Normal"; }, apply: applySubs });
    // When the operator fixed the start channel the choice is not the viewer's: the row is left out.
    if (!operatorStart()) {
      rows.push({ label: "Al encender la TV", values: ["last", "first"], get: function () { return state.prefs.start; },
        set: function (v) { state.prefs.start = v; }, show: function (v) { return v === "first" ? "Canal de inicio" : "Último canal visto"; } });
    }
    if (state.xc) {
      rows.push({ label: "Otro servidor", note: state.xc.user + " · " + (state.xc.name || "Este mismo servidor"), action: openXtream });
      if (DIRECT) rows.push({ label: "Cambiar de proveedor", note: "Vuelve al inicio de la app, para entrar con la dirección de un servidor Nodo", action: toLauncher });
      else rows.push({ label: "Volver a Nodo", note: "Deja el otro servidor y vuelve a la cuenta de Nodo de esta TV", action: xcExit });
    } else {
      rows.push({ label: "Mi cuenta", note: "Estado de cuenta y cerrar sesión", action: showStatement });
      rows.push({ label: "Prueba de red", note: "Velocidad y estabilidad de la conexión", action: openNet });
      if (hasRadio()) rows.push({ label: "Radio", note: radioList().length + " emisoras", action: openRadio });
      rows.push({ label: "Otro servidor", note: "Ver los canales de otro servidor con su usuario y contraseña", action: openXtream });
    }
    if (state.config && state.config.kids) {
      rows.push({ label: "Canales para niños", note: kidsList().length + " canales", action: openKidsEdit });
      rows.push({ label: "Tiempo de pantalla al día", values: ["", "30", "60", "90", "120", "180", "240"],
        get: function () { return localStorage.getItem(KEY_KIDS_LIMIT) || ""; },
        set: function (v) { if (v) localStorage.setItem(KEY_KIDS_LIMIT, v); else localStorage.removeItem(KEY_KIDS_LIMIT); },
        show: function (v) { return v ? minutesText(Number(v) * 60) + " en modo niños" : "Sin límite"; } });
      rows.push({ label: "Hora de dormir", values: ["", "19:00", "19:30", "20:00", "20:30", "21:00", "21:30", "22:00"], get: bedtimeAt,
        set: function (v) { if (v) localStorage.setItem(KEY_KIDS_BED, v); else localStorage.removeItem(KEY_KIDS_BED); localStorage.removeItem(KEY_BED_OK); },
        show: function (v) { return v ? "A las " + v + " · hasta las 6:00" : "Sin horario"; } });
      if (localStorage.getItem(KEY_KIDS_PIN)) {
        rows.push({ label: "Cambiar el PIN de la familia", action: function () { openPin("set", function () { openSettings("Cambiar el PIN de la familia"); }); } });
      }
      if (!kidsMode()) {
        rows.push({ label: "Volver al modo niños", action: function () { sessionStorage.removeItem(KEY_KIDS_OFF); showKids(); } });
      }
    }
    if (fromApp) rows.push({ label: "Cambiar servidor", action: function () { history.back(); } });
    rows.push({ label: "Bloquear controles", note: "Para desbloquear: mantener OK 3 segundos", action: lockControls });
    rows.push({ label: "Volver a la TV", action: closeSettings });
    return rows;
  }

  // openSettings opens Ajustes on the first row, or on the row labelled at (coming back from its screen).
  function openSettings(at) {
    if (!state.config && !state.xc) return;
    if (kidsMode()) { showKids(); return; } // Ajustes are for the grown-ups: out of kids mode first (with the PIN)
    state.settingsSel = 0;
    if (typeof at === "string") {
      settingRows().forEach(function (r, i) { if (r.label === at) state.settingsSel = i; });
    }
    state.logoutArmed = false;
    show("settings");
    clock();
    renderSettings();
  }

  function closeSettings() {
    show("");
    var ch = state.channels[state.current];
    if (ch) banner(ch, "");
  }

  function renderSettings() {
    var rows = settingRows();
    if (state.settingsSel >= rows.length) state.settingsSel = rows.length - 1;
    fillRows($("settings-rows"), rows, state.settingsSel, function (i) {
      state.settingsSel = i;
      settingStep(1);
    });
    renderMe();
  }

  // fillRows draws a list of rows (a choice with ◀ ▶, or an action) with one selected.
  function fillRows(box, rows, sel, pick) {
    box.innerHTML = "";
    rows.forEach(function (r, i) {
      var b = el("button", "srow" + (i === sel ? " sel" : "") + (r.action ? " act" : ""));
      b.type = "button";
      b.appendChild(el("span", "slabel", r.label));
      if (r.action && r.note) b.appendChild(el("span", "snote", r.note + "  ›"));
      if (!r.action) {
        var v = el("span", "sval");
        v.appendChild(el("i", "arrow", "◀"));
        v.appendChild(el("span", "", r.show(r.get())));
        v.appendChild(el("i", "arrow", "▶"));
        b.appendChild(v);
      }
      b.addEventListener("click", function () { pick(i); });
      box.appendChild(b);
    });
    // A list longer than its box scrolls: the remote's row stays in view, as the mouse wheel or a finger can move it.
    // Measured once the browser laid it out (old TVs get their gaps then), before it paints.
    requestAnimationFrame(function () { keepInView(box, sel); });
  }

  // keepInView scrolls a list so its row shows whole and clear of the faded edge, then marks which edges hide more.
  function keepInView(box, sel) {
    var on = box.children[sel];
    if (on) {
      var room = 2.5 * parseFloat(getComputedStyle(document.documentElement).fontSize);
      var b = box.getBoundingClientRect(), r = on.getBoundingClientRect(), at = box.scrollTop;
      if (r.top - b.top < room) at -= room - (r.top - b.top);
      else if (b.bottom - r.bottom < room) at += room - (b.bottom - r.bottom);
      box.scrollTop = Math.max(0, Math.min(at, box.scrollHeight - box.clientHeight));
    }
    edgeFade(box);
  }

  // edgeFade fades the top or the bottom of a list when there is more that way.
  function edgeFade(box) {
    box.classList.toggle("more-t", box.scrollTop > 1);
    box.classList.toggle("more-b", box.scrollTop + box.clientHeight < box.scrollHeight - 1);
  }
  Array.prototype.forEach.call(document.querySelectorAll(".settings-rows"), function (box) {
    box.addEventListener("scroll", function () { edgeFade(box); });
  });

  // settingStep changes the value of the selected row (or runs its action).
  function settingStep(step) {
    stepRow(settingRows()[state.settingsSel], step);
    if (state.view === "settings") renderSettings();
  }

  function stepRow(r, step) {
    if (!r) return;
    if (r.action) {
      if (step > 0) r.action();
      return;
    }
    var at = 0;
    for (var i = 0; i < r.values.length; i++) if (r.values[i] === r.get()) at = i;
    r.set(r.values[(at + step + r.values.length) % r.values.length]);
    savePrefs();
    if (r.apply) r.apply();
  }

  // ---- Opciones: what changes while watching, over the picture ----

  function quickRows() {
    var ch = state.channels[state.current];
    var rows = [];
    rows.push({ label: "Volumen", values: volumeValues(), get: function () { return state.prefs.volume; },
      set: function (v) { state.prefs.volume = v; state.prefs.mute = false; }, show: function (v) { return v + " %"; }, apply: applyVolume });
    rows.push({ label: "Silencio", values: [false, true], get: function () { return state.prefs.mute; }, set: function (v) { state.prefs.mute = v; },
      show: function (v) { return v ? "Sí" : "No"; }, apply: applyVolume });
    if (ch && ch.audio && ch.audio.length > 1) {
      rows.push({ label: "Idioma del audio", values: ch.audio, get: function () { return audioOf(ch); },
        set: function (v) { state.prefs.audioBy[ch.key] = v; }, show: langName, apply: function () { tune(state.current); } });
    } else if (ch) {
      var only = ch.audio && ch.audio[0] && ch.audio[0] !== "und" ? langName(ch.audio[0]) : "Un solo audio";
      rows.push({ label: "Idioma del audio", values: [only], get: function () { return only; }, set: function () {}, show: function (v) { return v; } });
    }
    rows.push({ label: "Subtítulos", values: [false, true], get: function () { return state.prefs.subs; }, set: function (v) { state.prefs.subs = v; },
      show: function (v) { return v ? (captionTracks().length ? "Encendidos" : "Encendidos · este canal no trae") : "Apagados"; }, apply: applySubs });
    if (ch) {
      rows.push({ label: "Formato de pantalla", values: FIT_KEYS, get: function () { return fitOf(ch); },
        set: function (v) { if (v === state.prefs.fit) delete state.prefs.fitBy[ch.key]; else state.prefs.fitBy[ch.key] = v; },
        show: function (v) { return FITS[v]; }, apply: applyFit });
    }
    if (hasRadio()) rows.push({ label: "Radio", note: radioList().length + " emisoras", action: openRadio });
    rows.push({ label: "Más ajustes", action: function () { openSettings(); } });
    rows.push({ label: "Cerrar", action: closeQuick });
    return rows;
  }

  function openQuick() {
    if (!state.config || state.current < 0) return;
    if (kidsMode()) { showKids(); return; }
    closeList(true);
    state.quickSel = 0;
    var ch = state.channels[state.current];
    $("quick-title").textContent = ch ? "Opciones · " + ch.name : "Opciones";
    show("quick");
    renderQuick();
  }
  function closeQuick() {
    show("");
  }
  function renderQuick() {
    var rows = quickRows();
    if (state.quickSel >= rows.length) state.quickSel = rows.length - 1;
    fillRows($("quick-rows"), rows, state.quickSel, function (i) {
      state.quickSel = i;
      quickStep(1);
    });
  }
  function quickStep(step) {
    stepRow(quickRows()[state.quickSel], step);
    if (state.view === "quick") renderQuick();
  }

  function renderMe() {
    var box = $("me-facts");
    box.innerHTML = "";
    var add = function (k, v) {
      if (!v) return;
      var d = el("div");
      d.appendChild(el("span", "", k));
      d.appendChild(el("b", "", v));
      box.appendChild(d);
    };
    var a = state.account || {};
    var states = { activo: a.overdue ? "Activo · pago pendiente" : "Activo", corte: "En pausa por pago", pendiente: "Por activar", baja: "De baja" };
    add("Abonado", a.name ? a.name + (a.user ? " (" + a.user + ")" : "") : a.user || "");
    add("Estado", states[a.state] || a.state || "");
    if (a.expiresAt) add("Servicio hasta", new Date(a.expiresAt * 1000).toLocaleDateString("es", { day: "numeric", month: "long", year: "numeric" }));
    add("Este equipo", (KINDS[kind] || kind) + (state.config && state.config.label ? " · " + state.config.label : ""));
    add("Código del equipo", state.code);
    add("Servidor", state.xc ? state.xc.name || "Este mismo servidor" : appServer || location.host);
    add("Canales", String(state.channels.length));
    add("Reproducción", (appPlayer() ? "MPEG-TS por HTTP (app de Windows)" : "HLS") + (state.config && state.config.delivery && state.config.delivery !== "hls" ? " (operador: " + (DELIVERY_NAMES[state.config.delivery] || state.config.delivery) + ")" : ""));
    var n = state.net, tst = n.test;
    if (tst) add("Red de esta TV", mbps(tst.downMbps) + " · responde en " + tst.rttMs + " ms" + (tst.jitterMs > 40 ? " · inestable" : ""));
    if (n.opens) add("Abre un canal en", (n.openSum / n.opens / 1000).toFixed(1).replace(".", ",") + " s");
    if (n.opens) add("Cortes de imagen", n.stalls ? String(n.stalls) + " desde que se encendió" : "Ninguno desde que se encendió");
    add("Versión", APP_VERSION);
  }

  // ---- Guía: now and next, nothing more ----

  function openGuide() {
    if (kidsMode()) { showKids(); return; } // the guide lists every channel: not in kids mode
    if (!state.channels.length) return;
    state.guideSel = Math.max(0, state.current);
    state.dayFocus = false;
    show("guide");
    clock();
    renderGuide();
    loadGuide(true);
  }

  // The day of the channel picked in the guide: asked once it stays on a channel a moment, kept five minutes.
  var dayTimer = 0;
  function loadDay(key) {
    if (state.xc) xcGuide(false);
    var d = state.day[key];
    if (d && Date.now() - d.at < 300000) return;
    clearTimeout(dayTimer);
    dayTimer = setTimeout(function () {
      var ask = state.xc
        ? xcEpg(state.channels.filter(function (c) { return c.key === key; })[0] || { id: 0 }, 60).then(function (l) { return { status: 200, data: { programmes: l } }; })
        : call("GET", "/guia/" + encodeURIComponent(key) + "?horas=192");
      ask.then(function (r) {
        if (r.status !== 200 || !r.data) return;
        state.day[key] = { at: Date.now(), list: r.data.programmes || [] };
        var c = state.channels[state.guideSel];
        if (state.view === "guide" && c && c.key === key) renderDay();
      }).catch(function () {});
    }, 250);
  }

  function dayName(unix) {
    var d = new Date(unix * 1000), t = new Date();
    var days = Math.round((new Date(d.getFullYear(), d.getMonth(), d.getDate()) - new Date(t.getFullYear(), t.getMonth(), t.getDate())) / 86400000);
    if (days === 0) return "HOY";
    if (days === 1) return "MAÑANA";
    return ["DOMINGO", "LUNES", "MARTES", "MIÉRCOLES", "JUEVES", "VIERNES", "SÁBADO"][d.getDay()];
  }

  // dayLists splits a channel's programmes by day, from what is on now: [{name, date, items}].
  function dayLists(key) {
    var d = state.day[key];
    if (!d) return null;
    var t = Date.now() / 1000, out = [], by = {};
    d.list.forEach(function (p) {
      if (p.end && p.end <= t) return;
      var day = p.start ? new Date(Math.max(p.start, t) * 1000).toDateString() : "";
      if (!by[day]) {
        var at = p.start ? Math.max(p.start, t) : t;
        by[day] = { name: dayName(at), date: new Date(at * 1000).getDate(), items: [] };
        out.push(by[day]);
      }
      by[day].items.push(p);
    });
    return out;
  }

  // The day panel's picked programme, while the remote is in it.
  function dayPicked() {
    var c = state.channels[state.guideSel];
    var days = c && dayLists(c.key);
    var day = days && days[state.dayOff];
    return day ? day.items[state.daySel] || null : null;
  }

  // ---- reminders of programmes of the guide ----

  function guideReminders() {
    var t = Date.now() / 1000;
    try {
      return JSON.parse(localStorage.getItem(KEY_GUIDE_REMIND) || "[]").filter(function (r) { return r.start + 600 > t; });
    } catch (e) { return []; }
  }

  function reminded(key, p) {
    return guideReminders().some(function (r) { return r.key === key && r.start === p.start; });
  }

  // toggleReminder asks to be told when a programme begins, or stops asking.
  function toggleReminder(key, p) {
    var list = guideReminders(), had = false;
    list = list.filter(function (r) { if (r.key === key && r.start === p.start) { had = true; return false; } return true; });
    if (!had) list.push({ key: key, start: p.start, title: p.title });
    localStorage.setItem(KEY_GUIDE_REMIND, JSON.stringify(list.slice(-30)));
    return !had;
  }

  function renderDay() {
    var box = $("guide-day");
    box.innerHTML = "";
    box.className = "guide-day" + (state.dayFocus ? " focus" : "");
    $("guide-rows").className = "guide-rows" + (state.dayFocus ? " away" : ""); // one ring on the screen: where the remote is
    var c = state.channels[state.guideSel];
    if (!c) return;
    var head = el("h2");
    head.appendChild(el("small", "", "PROGRAMACIÓN"));
    head.appendChild(document.createTextNode(c.name));
    box.appendChild(head);
    var days = dayLists(c.key);
    if (!days) { box.appendChild(el("p", "empty", "Cargando…")); return; }
    if (!days.length) { box.appendChild(el("p", "empty", "Este canal no tiene programación para las próximas horas.")); return; }
    if (!state.dayFocus) state.dayOff = 0;
    state.dayOff = Math.max(0, Math.min(state.dayOff, days.length - 1));
    var day = days[state.dayOff], list = day.items, t = Date.now() / 1000;
    // Which day, and whether there are more: ◀ ▶ walk them while the remote is here.
    var nav = el("div", "dnav");
    nav.appendChild(el("span", "arrow" + (state.dayFocus ? "" : " off"), state.dayOff > 0 ? "◀" : ""));
    nav.appendChild(el("b", "", day.name + (day.name === "HOY" || day.name === "MAÑANA" ? "" : " " + day.date)));
    nav.appendChild(el("span", "arrow" + (state.dayFocus ? "" : " off"), state.dayOff < days.length - 1 ? "▶" : ""));
    box.appendChild(nav);
    state.daySel = Math.max(0, Math.min(state.daySel, list.length - 1));
    // Keep the picked programme in view: a few before it at most.
    var from = state.dayFocus ? Math.max(0, state.daySel - 2) : 0;
    list.slice(from, from + 7).forEach(function (p, k) {
      var i = from + k;
      var on = p.start && p.start <= t && (!p.end || t < p.end);
      var sel = state.dayFocus ? i === state.daySel : i === 0;
      var row = el("div", "prog" + (on ? " now" : "") + (state.dayFocus && sel ? " sel" : ""));
      row.appendChild(el("time", "", on ? "AHORA" : p.start ? hhmm(p.start) : ""));
      var title = el("b", "", p.title);
      if (!on && p.start && reminded(c.key, p)) title.insertBefore(el("i", "bell", "⏰"), title.firstChild);
      row.appendChild(title);
      if (on) {
        var pct = progress(p);
        if (pct >= 0) {
          var bar = el("div", "bar"), fill = el("i");
          fill.style.width = pct.toFixed(1) + "%";
          bar.appendChild(fill);
          row.appendChild(bar);
        }
      }
      if (sel && p.description) row.appendChild(el("p", "", p.description));
      box.appendChild(row);
    });
    // A long description can make the day taller than the card: the last programmes go rather than show cut.
    requestAnimationFrame(function () {
      var bottom = box.getBoundingClientRect().bottom - parseFloat(getComputedStyle(box).paddingBottom), rows = box.querySelectorAll(".prog");
      for (var k = rows.length - 1; k > 0 && rows[k].getBoundingClientRect().bottom > bottom; k--) box.removeChild(rows[k]);
    });
  }

  // dayHint says what the keys do in the day panel, for the programme picked.
  function dayHint() {
    var c = state.channels[state.guideSel], p = dayPicked(), t = Date.now() / 1000;
    var ok = "OK ver este canal";
    if (c && p && p.start > t) ok = reminded(c.key, p) ? "OK quitar el aviso" : "OK avisarme cuando empiece";
    return "▲ ▼ recorrer · ◀ ▶ otro día · " + ok + " · Atrás volver a la TV";
  }

  function renderGuide() {
    var box = $("guide-rows");
    box.innerHTML = "";
    var picked = state.channels[state.guideSel];
    if (picked) loadDay(picked.key);
    renderDay();
    $("guide-hint").textContent = state.dayFocus ? dayHint() : "▲ ▼ recorrer · ▶ programación de los próximos días · OK ver ahora · Atrás volver a la TV";
    var n = state.channels.length;
    var from = Math.max(0, Math.min(state.guideSel - 2, n - GUIDE_ROWS));
    state.channels.slice(from, from + GUIDE_ROWS).forEach(function (c, k) {
      var i = from + k;
      var row = el("div", "grow" + (i === state.guideSel ? " sel" : ""));
      row.appendChild(el("span", "n", String(c.num)));
      row.appendChild(logoTile(c, ""));
      row.appendChild(el("span", "cname", c.name));
      var g = nowOf(c.key);
      var now = el("div", "gnow");
      now.appendChild(el("span", g && g.now ? "" : "none", g && g.now ? g.now.title : "Sin información de la programación"));
      var pct = g && g.now ? progress(g.now) : -1;
      if (pct >= 0) {
        var bar = el("div", "bar");
        var fill = el("i");
        fill.style.width = pct.toFixed(1) + "%";
        bar.appendChild(fill);
        now.appendChild(bar);
      }
      // What follows goes under it: the day panel beside has the rest of the picked channel.
      if (g && g.next) now.appendChild(el("small", "", "Después" + (g.next.start ? " " + hhmm(g.next.start) : "") + " · " + g.next.title));
      row.appendChild(now);
      row.addEventListener("click", function () { tune(i); });
      box.appendChild(row);
    });
  }

  // ---- Niños ----

  function kidsMode() {
    return !!(state.config && state.config.kids) && sessionStorage.getItem(KEY_KIDS_OFF) !== "1";
  }

  // kidsDefault tells whether a channel is one the operator offers in kids mode: those of the categories it marked for
  // kids, or every channel when it marked none.
  function kidsDefault() {
    var cats = {}, any = false;
    ((state.lineup && state.lineup.categories) || []).forEach(function (c) { if (c.kids) { cats[c.id] = true; any = true; } });
    return function (c) { return !any || !!cats[c.category]; };
  }

  function kidsPick() {
    try {
      var p = JSON.parse(localStorage.getItem(KEY_KIDS_PICK) || "{}");
      return { add: p.add || [], del: p.del || [] };
    } catch (e) {
      return { add: [], del: [] };
    }
  }

  function inKids(c, base, pick) {
    return (base(c) && pick.del.indexOf(c.key) < 0) || pick.add.indexOf(c.key) >= 0;
  }

  // kidsList gives the positions in state.channels of the kids-mode channels: the operator's, less those the family
  // took out, plus those it added.
  function kidsList() {
    var base = kidsDefault(), pick = kidsPick(), out = [];
    state.channels.forEach(function (c, i) { if (inKids(c, base, pick)) out.push(i); });
    return out;
  }

  function setKids(c, on) {
    var base = kidsDefault()(c), pick = kidsPick();
    var drop = function (list) { var i = list.indexOf(c.key); if (i >= 0) list.splice(i, 1); };
    drop(pick.add);
    drop(pick.del);
    if (on && !base) pick.add.push(c.key);
    if (!on && base) pick.del.push(c.key);
    localStorage.setItem(KEY_KIDS_PICK, JSON.stringify(pick));
  }

  // ---- Ajustes → Canales para niños ----

  function kidsEditRows() {
    var base = kidsDefault(), pick = kidsPick();
    var rows = state.channels.map(function (c) {
      return { label: c.num + "  " + c.name, values: [false, true], get: function () { return inKids(c, base, kidsPick()); },
        set: function (v) { setKids(c, v); }, show: function (v) { return v ? "✓ Para niños" : "No"; } };
    });
    rows.push({ label: "Volver a los del operador", action: function () { localStorage.removeItem(KEY_KIDS_PICK); } });
    rows.push({ label: "Listo", action: function () { openSettings("Canales para niños"); } });
    return rows;
  }

  function openKidsEdit() {
    state.kidsEditSel = 0;
    show("kidsedit");
    renderKidsEdit();
  }

  function renderKidsEdit() {
    var rows = kidsEditRows();
    fillRows($("kidsedit-rows"), rows, state.kidsEditSel, function (i) {
      state.kidsEditSel = i;
      kidsEditStep(1);
    });
    $("kidsedit-count").textContent = kidsList().length + " de " + state.channels.length + " canales";
    var sel = $("kidsedit-rows").children[state.kidsEditSel];
    if (sel && sel.scrollIntoView) sel.scrollIntoView({ block: "nearest" });
  }

  function kidsEditStep(step) {
    var r = kidsEditRows()[state.kidsEditSel];
    if (r && !r.action) {
      r.set(!r.get());
    } else {
      stepRow(r, step);
    }
    if (state.view === "kidsedit") renderKidsEdit();
  }

  function showKids() {
    if (bedtime()) {
      showBed();
      return;
    }
    if (timeUp()) {
      showRest("time");
      return;
    }
    var left = kidsLeft();
    $("kids-left").hidden = left < 0;
    if (left >= 0) $("kids-left").textContent = "Te quedan " + minutesText(left);
    stop();
    loadGuide();
    var at = kidsList().indexOf(state.current);
    state.kidsSel = at < 0 ? 0 : at;
    show("kids");
    renderKids();
  }

  function renderKids() {
    var box = $("kids-tiles");
    box.innerHTML = "";
    var per = 6;
    var from = Math.floor(Math.max(0, state.kidsSel) / per) * per;
    var list = kidsList();
    radioDoors();
    if (state.kidsSel === -2 && $("kids-radio").hidden) state.kidsSel = -1;
    $("kids-exit").className = "kids-exit" + (state.kidsSel === -1 ? " sel" : "");
    $("kids-radio").className = "kids-exit kids-radio" + (state.kidsSel === -2 ? " sel" : "");
    list.slice(from, from + per).forEach(function (ci, k) {
      var i = from + k, c = state.channels[ci];
      var t = el("button", "ktile" + (i === state.kidsSel ? " sel" : "") + (c.thumb ? " photo" : ""));
      t.type = "button";
      var color = KIDS_PALETTE[i % KIDS_PALETTE.length];
      t.style.background = color;
      // The content goes in a layer the size of the tile: inside a button, Chrome 68 (2020 TVs) measures widths
      // against the longest line, so a long programme ran out of the tile and its bar filled it.
      var kin = el("span", "kin");
      t.appendChild(kin);
      var g = nowOf(c.key), now = g && g.now ? g.now : null;
      if (c.thumb) {
        // A photo of what is on, renewed every minute and a half (the server cuts one as often).
        var img = el("img", "kthumb");
        img.alt = "";
        img.src = c.thumb + "?t=" + Math.floor(Date.now() / 90000);
        img.onerror = function () { img.parentNode && img.parentNode.removeChild(img); t.className = t.className.replace(" photo", ""); };
        kin.appendChild(img);
        var info = el("div", "kinfo");
        info.appendChild(logoTile(c, "round", KIDS_PALETTE));
        var tx = el("div", "ktext");
        tx.appendChild(el("span", "kname", c.name));
        if (now) tx.appendChild(el("span", "know", now.title));
        info.appendChild(tx);
        kin.appendChild(info);
      } else {
        // The circle never takes the tile's own colour, or the logo vanishes into it.
        kin.appendChild(logoTile(c, "round", KIDS_PALETTE.filter(function (x) { return x !== color; })));
        kin.appendChild(el("span", "kname", c.name));
        if (now) kin.appendChild(el("span", "know", now.title));
      }
      var pct = now ? progress(now) : -1;
      if (pct >= 0) {
        var bar = el("div", "kbar"), fill = el("i");
        fill.style.width = pct.toFixed(1) + "%";
        bar.appendChild(fill);
        bar.style.width = c.thumb ? "100%" : "70%";
        (c.thumb ? kin.querySelector(".ktext") : kin).appendChild(bar);
      }
      t.addEventListener("click", function () { tune(ci); });
      box.appendChild(t);
    });
  }

  // Holding Back for 3 seconds leaves kids mode on this TV until the app is opened again.
  var backState = { timer: 0, held: false };
  function backDown() {
    if (backState.timer) return;
    backState.held = false;
    $("kids-hint").className = "kids-hint on";
    backState.timer = setTimeout(function () {
      backState.held = true;
      $("kids-hint").className = "kids-hint";
      openPin("leave", leaveKids);
    }, 3000);
  }

  // askLeaveKids is the grown-ups' way out of kids mode: the family PIN first (a keypad, the remote's digits or a keyboard).
  function askLeaveKids() {
    $("mousebar").hidden = true;
    openPin("leave", leaveKids);
  }

  // kidsStep moves through the kids' channels only.
  function kidsStep(d) {
    var kl = kidsList();
    if (!kl.length) return;
    var at = kl.indexOf(state.current);
    tune(kl[((at < 0 ? 0 : at + d) % kl.length + kl.length) % kl.length]);
  }

  // leaveKids turns kids mode off on this TV until the app opens again (after the PIN).
  function leaveKids() {
    sessionStorage.setItem(KEY_KIDS_OFF, "1");
    $("kids-banner").hidden = true;
    show("");
    tune(state.current >= 0 ? state.current : startIndex());
  }

  // ---- the family's PIN ----

  var PIN_LEN = 4;
  var PIN_KEYS = ["1", "2", "3", "4", "5", "6", "7", "8", "9", "⌫", "0", "✓"];

  // openPin asks for the PIN and runs done once it is right. Without a PIN yet the family chooses one (twice).
  // why: "leave" (leaving kids mode), "bed" (going on after bedtime) or "set" (a new PIN, from Ajustes). Back goes
  // back where it was.
  function openPin(why, done) {
    var saved = localStorage.getItem(KEY_KIDS_PIN) || "";
    state.pin = { why: why, done: done, typed: "", first: "", creating: !saved || why === "set", sel: 0, back: state.view };
    show("pin");
    renderPin("");
  }

  function renderPin(error) {
    var p = state.pin;
    $("pin-title").textContent = p.creating ? (p.first ? "Repita el PIN" : "Elija un PIN de la familia") : "PIN de la familia";
    $("pin-text").textContent = p.creating
      ? "Cuatro números que solo sepan las personas adultas. Se pedirá para salir del modo niños, después de la hora de dormir y para dar más tiempo de tele."
      : p.why === "bed" ? "Para seguir viendo después de la hora de dormir."
      : p.why === "time" ? "Para dar media hora más de tele hoy." : "Para salir del modo niños.";
    var dots = $("pin-dots");
    dots.innerHTML = "";
    for (var i = 0; i < PIN_LEN; i++) dots.appendChild(el("i", i < p.typed.length ? "on" : ""));
    var pad = $("pin-pad");
    pad.innerHTML = "";
    PIN_KEYS.forEach(function (k, i) {
      var b = el("button", i === p.sel ? "sel" : "", k === "⌫" ? "" : k);
      b.type = "button";
      // The erase key is drawn: the fonts of many TVs have no ⌫ and showed an empty box.
      if (k === "⌫") { b.setAttribute("aria-label", "Borrar"); b.appendChild(eraseIcon()); }
      b.addEventListener("click", function () { p.sel = i; pinKey(k); });
      pad.appendChild(b);
    });
    $("pin-error").textContent = error || "";
  }

  function eraseIcon() {
    var ns = "http://www.w3.org/2000/svg";
    var s = document.createElementNS(ns, "svg");
    s.setAttribute("viewBox", "0 0 24 24");
    s.setAttribute("class", "pin-erase");
    s.setAttribute("aria-hidden", "true");
    var path = document.createElementNS(ns, "path");
    path.setAttribute("d", "M9 5h11a1 1 0 0 1 1 1v12a1 1 0 0 1-1 1H9l-6-7zM12 9l6 6M18 9l-6 6");
    s.appendChild(path);
    return s;
  }

  function pinKey(k) {
    var p = state.pin;
    if (!p) return;
    if (k === "⌫") p.typed = p.typed.slice(0, -1);
    else if (k === "✓") { if (p.typed.length === PIN_LEN) pinDone(); return; }
    else if (p.typed.length < PIN_LEN) p.typed += k;
    if (p.typed.length === PIN_LEN) { pinDone(); return; }
    renderPin("");
  }

  function pinDone() {
    var p = state.pin;
    if (p.creating && !p.first) {
      p.first = p.typed;
      p.typed = "";
      renderPin("");
      return;
    }
    if (p.creating) {
      if (p.typed !== p.first) {
        p.first = "";
        p.typed = "";
        renderPin("No coinciden. Elija el PIN otra vez.");
        return;
      }
      localStorage.setItem(KEY_KIDS_PIN, p.typed);
    } else if (p.typed !== localStorage.getItem(KEY_KIDS_PIN)) {
      p.typed = "";
      renderPin("PIN incorrecto");
      return;
    }
    state.pin = null;
    p.done();
  }

  function cancelPin() {
    var p = state.pin;
    state.pin = null;
    if (p && p.back === "bed") showRest(state.rest || "bed");
    else if (p && p.back === "settings") openSettings("Cambiar el PIN de la familia");
    else showKids();
  }

  // ---- bedtime ----

  function bedtimeAt() {
    return localStorage.getItem(KEY_KIDS_BED) || "";
  }

  // bedtime reports kids mode resting now: from the family's hour until 6 in the morning, unless an adult let it go on.
  function bedtime() {
    var at = bedtimeAt();
    if (!at || !kidsMode()) return false;
    if (Number(localStorage.getItem(KEY_BED_OK) || 0) > Date.now()) return false;
    var d = new Date(), mins = d.getHours() * 60 + d.getMinutes();
    var parts = at.split(":"), bed = Number(parts[0]) * 60 + Number(parts[1]);
    return mins >= bed || mins < 6 * 60;
  }

  function showBed() {
    showRest("bed");
  }

  // showRest is the screen of kids mode resting: "bed" (bedtime) or "time" (the day's screen time used up).
  function showRest(why) {
    stop();
    state.rest = why;
    var time = why === "time";
    $("bed").className = "screen bed" + (time ? " time" : "");
    $("bed-icon").textContent = time ? "⏳" : "🌙";
    $("bed-title").textContent = time ? "Se acabó el tiempo de hoy" : "Hora de dormir";
    $("bed-text").textContent = time ? "Mañana hay más tele. ¡Hora de jugar a otra cosa!" : "Mañana seguimos viendo. ¡Buenas noches!";
    show("bed");
  }

  // ---- screen time ----

  function kidsUsage() {
    try {
      var u = JSON.parse(localStorage.getItem(KEY_KIDS_USED) || "{}");
      if (u.day === today()) return { day: u.day, sec: u.sec || 0, extra: u.extra || 0 };
    } catch (e) {}
    return { day: today(), sec: 0, extra: 0 };
  }

  // kidsLeft is the screen time left today in seconds, or -1 without a limit.
  function kidsLeft() {
    var limit = Number(localStorage.getItem(KEY_KIDS_LIMIT) || 0);
    if (!limit) return -1;
    var u = kidsUsage();
    return Math.max(0, (limit + u.extra) * 60 - u.sec);
  }

  function timeUp() {
    return kidsMode() && kidsLeft() === 0;
  }

  // An adult's PIN adds half an hour to today.
  function addTime() {
    var u = kidsUsage();
    u.extra += 30;
    localStorage.setItem(KEY_KIDS_USED, JSON.stringify(u));
    showKids();
  }

  function minutesText(sec) {
    var m = Math.ceil(sec / 60), h = Math.floor(m / 60);
    return h ? h + " h" + (m % 60 ? " " + (m % 60) + " min" : "") : m + " min";
  }

  // Every 15 s of a channel playing in kids mode counts; at the limit the picture rests.
  setInterval(function () {
    if (!kidsMode() || state.view !== "" || state.current < 0 || kidsLeft() < 0) return;
    var u = kidsUsage();
    u.sec += 15;
    localStorage.setItem(KEY_KIDS_USED, JSON.stringify(u));
    if (timeUp()) showRest("time");
  }, 15000);

  // An adult's PIN lets kids mode go on until 6 in the morning.
  function bedUnlock() {
    var until = new Date();
    if (until.getHours() >= 6) until.setDate(until.getDate() + 1);
    until.setHours(6, 0, 0, 0);
    localStorage.setItem(KEY_BED_OK, String(until.getTime()));
    showKids();
  }

  setInterval(function () {
    if (bedtime() && state.view !== "bed" && state.view !== "pin" && state.view !== "settings" && state.view !== "kidsedit") showBed();
  }, 30000);
  function backUp() {
    clearTimeout(backState.timer);
    backState.timer = 0;
    $("kids-hint").className = "kids-hint";
    return !backState.held;
  }

  // ---- Radio: the operator's stations, heard through this Nodo ----
  // The stations come from GET /nodo/v1/radios, each with an address on this Nodo (the station's own never reaches
  // the TV). While the radio plays the picture rests; Atrás stops it and goes back to the channel. In kids mode only
  // the stations the operator marked for kids are listed. Doors: Opciones, the mouse bar and, in kids mode, a button
  // over the tiles. The song's title, when the station sends one, comes from GET /nodo/v1/radios/now.

  var KEY_RADIO = "nodo.radio.last";
  var radioAudio = $("radio-audio");
  var radio = { list: [], sel: 0, playing: -1, current: null, phase: "", timer: 0, fails: 0, now: {} };

  function radioList() {
    var kids = kidsMode();
    return radio.list.filter(function (r) { return !kids || r.kids; });
  }
  function hasRadio() { return radioList().length > 0; }

  // loadRadios asks for the stations; the doors show only when there are some. Without a Nodo there are none.
  function loadRadios() {
    if (DIRECT || state.xc || !state.token) {
      radio.list = [];
      radioDoors();
      return Promise.resolve();
    }
    return call("GET", "/radios").then(function (r) {
      if (r.status === 200 && r.data && r.data.radios) radio.list = r.data.radios;
      radioDoors();
    }).catch(function () {});
  }

  function radioDoors() {
    $("kids-radio").hidden = !(kidsMode() && hasRadio());
  }
  // The operator's changes show within a quarter of an hour; opening the Radio asks at once.
  setInterval(function () { if (state.view !== "radio") loadRadios(); }, 15 * 60 * 1000);

  function openRadio() {
    var l = radioList();
    if (!l.length) return;
    closeList(true);
    stop(); // the picture rests while the radio plays
    state.attempt++; // a channel still opening does not come back over the radio
    state.loading = false;
    var last = localStorage.getItem(KEY_RADIO);
    radio.sel = 0;
    for (var i = 0; i < l.length; i++) if (l[i].key === last) radio.sel = i;
    show("radio");
    clock();
    playRadio(radio.sel);
    // The list may have changed in the panel since it was asked: ask again, keeping the station that plays.
    loadRadios().then(function () {
      if (state.view !== "radio") return;
      var now = radioList(), playing = radio.current;
      if (!now.length) { closeRadio(); return; }
      var at = -1;
      for (var j = 0; playing && j < now.length; j++) if (now[j].key === playing.key) at = j;
      if (at < 0) { playRadio(0); return; }
      radio.playing = radio.sel = at;
      renderRadio();
    });
  }

  function stopRadio() {
    clearTimeout(radio.timer);
    radio.playing = -1;
    radio.current = null;
    radio.phase = "";
    radioAudio.removeAttribute("src");
    radioAudio.load();
  }

  function closeRadio() {
    stopRadio();
    show("");
    if (kidsMode()) showKids();
    else if (state.current >= 0) tune(state.current);
  }

  function playRadio(i) {
    var l = radioList();
    if (!l.length) return;
    i = (i + l.length) % l.length;
    clearTimeout(radio.timer);
    radio.sel = radio.playing = i;
    radio.current = l[i];
    radio.phase = "connecting";
    radio.fails = 0;
    radio.now = {};
    localStorage.setItem(KEY_RADIO, l[i].key);
    applyRadioVolume();
    radioAudio.src = l[i].url;
    var p = radioAudio.play();
    if (p && p.catch) p.catch(function () {});
    renderRadio();
  }

  function applyRadioVolume() {
    if (!radioAudio) return; // the volume is set once before this piece has run
    radioAudio.volume = state.prefs.volume / 100;
    radioAudio.muted = !!state.prefs.mute;
  }

  // A station that stops or does not answer is tried again by itself, a little later each time. The address may have
  // expired (a ticket lasts a day or two): the list is asked again first.
  function radioTrouble() {
    if (state.view !== "radio" || radio.playing < 0) return;
    radio.phase = "fail";
    radio.fails++;
    renderRadio();
    clearTimeout(radio.timer);
    radio.timer = setTimeout(function () {
      if (state.view !== "radio" || !radio.current) return;
      var key = radio.current.key;
      loadRadios().then(function () {
        var l = radioList(), at = 0;
        for (var i = 0; i < l.length; i++) if (l[i].key === key) at = i;
        var fails = radio.fails;
        playRadio(at);
        radio.fails = fails;
      });
    }, Math.min(30, 3 * radio.fails) * 1000);
  }
  radioAudio.addEventListener("playing", function () {
    radio.phase = "on";
    radio.fails = 0;
    if (state.view === "radio") renderRadio();
    setTimeout(radioNow, 2500); // the first title comes with the first seconds of audio
  });

  // radioNow asks what the stations play; only the one this TV plays has a title.
  function radioNow() {
    if (state.view !== "radio" || !radio.current || DIRECT || state.xc) return;
    call("GET", "/radios/now").then(function (r) {
      if (r.status !== 200 || !r.data || !r.data.now) return;
      var key = radio.current && radio.current.key, before = radio.now[key];
      radio.now = r.data.now;
      if (radio.now[key] !== before) renderRadio();
    }).catch(function () {});
  }
  setInterval(radioNow, 15 * 1000);
  radioAudio.addEventListener("waiting", function () { if (radio.phase === "on") { radio.phase = "connecting"; renderRadio(); } });
  radioAudio.addEventListener("error", function () { if (radioAudio.getAttribute("src")) radioTrouble(); });
  radioAudio.addEventListener("ended", radioTrouble);

  var RADIO_ROWS = 6;
  function renderRadio() {
    if (state.view !== "radio") return;
    var l = radioList(), box = $("radio-rows");
    box.innerHTML = "";
    var n = l.length;
    var from = Math.max(0, Math.min(radio.sel - 2, n - RADIO_ROWS));
    l.slice(from, from + RADIO_ROWS).forEach(function (st, k) {
      var i = from + k;
      var row = el("div", "grow rrow" + (i === radio.sel ? " sel" : "") + (i === radio.playing ? " playing" : ""));
      row.appendChild(logoTile(st, ""));
      var t = el("div", "gnow");
      t.appendChild(el("span", "", st.name));
      if (st.genre) t.appendChild(el("small", "", st.genre));
      row.appendChild(t);
      if (i === radio.playing) row.appendChild(el("span", "rmark", radio.phase === "on" ? "♪" : "…"));
      row.addEventListener("click", function () { playRadio(i); });
      box.appendChild(row);
    });
    var now = $("radio-now");
    now.innerHTML = "";
    var st = radio.current;
    if (!st) return;
    now.appendChild(logoTile(st, "rbig"));
    now.appendChild(el("h2", "", st.name));
    if (st.genre) now.appendChild(el("p", "rgenre", st.genre));
    if (radio.now[st.key] && radio.phase === "on") now.appendChild(el("p", "rtitle", radio.now[st.key]));
    var eq = el("div", "req" + (radio.phase === "on" && !state.prefs.mute ? " on" : ""));
    for (var b = 0; b < 5; b++) eq.appendChild(el("i"));
    now.appendChild(eq);
    var words = { connecting: "Conectando…", on: state.prefs.mute ? "En silencio" : "Sonando", fail: "La emisora no responde. Reintentamos solos…" };
    now.appendChild(el("p", "rstate" + (radio.phase === "fail" ? " bad" : ""), words[radio.phase] || ""));
  }

  // radioKey answers the remote while the radio is on screen.
  function radioKey(ev, k) {
    var n = radioList().length;
    if (k === 38) radio.sel = Math.max(0, radio.sel - 1);
    else if (k === 40) radio.sel = Math.min(n - 1, radio.sel + 1);
    else if (k === 33) radio.sel = Math.max(0, radio.sel - RADIO_ROWS);
    else if (k === 34) radio.sel = Math.min(n - 1, radio.sel + RADIO_ROWS);
    else if (k === 13) { playRadio(radio.sel); ev.preventDefault(); return; }
    else if (k === 427 || k === 428) { playRadio(radio.playing + (k === 427 ? 1 : -1)); ev.preventDefault(); return; } // ChannelUp, ChannelDown
    else if (BACK[k]) { closeRadio(); ev.preventDefault(); return; }
    else return;
    renderRadio();
    ev.preventDefault();
  }

  $("mb-radio").addEventListener("click", function () { if (state.view === "radio") closeRadio(); else { show(""); openRadio(); } });
  $("kids-radio").addEventListener("click", function () { openRadio(); });

  // ---- remote control and keyboard ----

  function dialDigit(d) {
    var max = 0;
    state.channels.forEach(function (c) { if (c.num > max) max = c.num; });
    var width = Math.max(1, Math.min(4, String(max).length));
    state.dial = (state.dial + d).slice(-width);
    var box = $("dial");
    box.innerHTML = "";
    for (var k = 0; k < width; k++) box.appendChild(el("span", k < state.dial.length ? "" : "empty", state.dial.charAt(k)));
    box.setAttribute("aria-label", "Número tecleado: " + state.dial);
    box.hidden = false;
    clearTimeout(state.dialTimer);
    state.dialTimer = setTimeout(function () {
      var n = Number(state.dial);
      state.dial = "";
      box.hidden = true;
      for (var i = 0; i < state.channels.length; i++) {
        if (state.channels[i].num === n) {
          closeList(true);
          return tune(i);
        }
      }
    }, state.dial.length >= width ? 400 : 1500);
  }

  // Arrows move the focus between the buttons of a full screen (TV remotes have no Tab).
  function moveFocus(screen, step) {
    var items = Array.prototype.filter.call(screen.querySelectorAll("button, input, a[href]"), function (e) { return !e.hidden && e.offsetParent !== null; });
    if (!items.length) return;
    var at = items.indexOf(document.activeElement);
    items[at < 0 ? 0 : Math.max(0, Math.min(items.length - 1, at + step))].focus();
  }

  // ---- controls locked ----

  // Locked, the remote and the screen do nothing (no channel, no menu, no volume): only OK held 3 s, or the padlock
  // held with the mouse or a finger, unlocks. A key or a touch shows how. It stays locked after the TV turns off.
  // The padlock keeps its place whatever the notice says, and its ring fills up while it is held.
  var LOCK_HOLD = 3000, LOCK_HIDE = 3000;
  var LOCK_RING = 2 * Math.PI * 45; // the ring's length, r = 45 (tv.css draws it)
  var lock = { timer: 0, hint: 0, frame: 0, box: null, words: null, ring: null, pointer: false };
  function locked() { return localStorage.getItem(KEY_LOCK) === "1"; }
  function lockBox() {
    if (lock.box) return lock.box;
    var box = el("div", "lock-hint");
    box.setAttribute("role", "status");
    box.hidden = true;
    lock.words = el("span", "lock-words");
    var pad = el("button", "lock-pad");
    pad.type = "button";
    pad.setAttribute("aria-label", "Mantener presionado para desbloquear");
    pad.innerHTML = '<svg viewBox="0 0 100 100" aria-hidden="true"><circle class="lock-track" cx="50" cy="50" r="45"/>' +
      '<circle class="lock-ring" cx="50" cy="50" r="45" transform="rotate(-90 50 50)"/>' +
      '<path class="lock-shut" d="M33 47h34v24H33zM40 47V37a10 10 0 0 1 20 0v10"/>' +
      '<path class="lock-open" d="M33 47h34v24H33zM40 47V31a10 10 0 0 1 20 0"/></svg>';
    lock.ring = pad.querySelector(".lock-ring");
    box.appendChild(lock.words);
    box.appendChild(pad);
    var start = function (ev) { ev.preventDefault(); lock.pointer = true; unlockHold(true); };
    pad.addEventListener("mousedown", start);
    pad.addEventListener("touchstart", start, { passive: false });
    // Held until it is let go, wherever the finger or the mouse is by then.
    ["mouseup", "touchend", "touchcancel"].forEach(function (type) {
      document.addEventListener(type, function () { unlockHold(false); }, true);
    });
    window.addEventListener("blur", function () { unlockHold(false); });
    document.body.appendChild(box);
    lock.box = box;
    return box;
  }
  function lockRing(done) {
    lock.ring.style.strokeDasharray = LOCK_RING;
    lock.ring.style.strokeDashoffset = LOCK_RING * (1 - done);
  }
  // The notice goes away by itself after a moment; only a hold in course keeps it.
  function lockHint(text) {
    var box = lockBox();
    lock.words.textContent = text || (lock.pointer ? "Controles bloqueados · mantenga el candado" : "Controles bloqueados · mantenga OK para desbloquear");
    box.classList.toggle("open", !locked());
    box.hidden = false;
    clearTimeout(lock.hint);
    lock.hint = setTimeout(function () { if (!lock.timer) box.hidden = true; }, LOCK_HIDE);
  }
  function lockControls() {
    localStorage.setItem(KEY_LOCK, "1");
    closeSettings();
    lockHint();
    lockRing(0);
  }
  function unlockHold(down) {
    if (!down) {
      if (!lock.timer) return;
      clearTimeout(lock.timer);
      lock.timer = 0;
      cancelAnimationFrame(lock.frame);
      lockHint();
      lockRing(0);
      return;
    }
    if (lock.timer || !locked()) return;
    lockHint("Siga manteniendo…");
    clearTimeout(lock.hint);
    var from = Date.now();
    var draw = function () {
      lockRing(Math.min(1, (Date.now() - from) / LOCK_HOLD));
      if (lock.timer) lock.frame = requestAnimationFrame(draw);
    };
    lock.timer = setTimeout(function () {
      lock.timer = 0;
      cancelAnimationFrame(lock.frame);
      localStorage.removeItem(KEY_LOCK);
      lockHint("Controles desbloqueados");
      lockRing(1);
    }, LOCK_HOLD);
    draw();
  }
  // A touch or a click anywhere but the padlock does nothing while locked.
  ["click", "mousedown", "touchstart", "contextmenu", "wheel"].forEach(function (type) {
    document.addEventListener(type, function (ev) {
      if (!locked() || (lock.box && lock.box.contains(ev.target))) return;
      ev.preventDefault();
      ev.stopPropagation();
      if (type === "wheel" || lock.timer) return;
      lock.pointer = true;
      lockHint();
      lockRing(0);
    }, { capture: true, passive: false });
  });

  var okState = { timer: 0, held: false };
  var BACK = { 8: true, 27: true, 461: true, 10009: true }; // Backspace, Escape, webOS Back, Tizen Return
  var GUIDE = { 71: true, 458: true, 10073: true }; // g, webOS Guide, Tizen Guide

  document.addEventListener("keydown", function (ev) {
    if (locked()) {
      ev.preventDefault();
      if (ev.keyCode === 13) { if (!ev.repeat) unlockHold(true); }
      else if (!lock.timer) { lock.pointer = false; lockHint(); lockRing(0); }
      return;
    }
    state.soundOK = true;
    state.lastKey = Date.now();
    if (video.muted && !state.prefs.mute) video.muted = false; // the first key gives the sound back
    // Volume: the keyboard's + and - and its volume keys (a TV keeps its own volume keys).
    if (!typing0(ev)) {
      var vk = ev.keyCode, name = ev.key || "";
      if (vk === 187 || vk === 107 || vk === 175 || vk === 447 || name === "+" || name === "AudioVolumeUp") { changeVolume(1); ev.preventDefault(); return; }
      if (vk === 189 || vk === 109 || vk === 174 || vk === 448 || name === "-" || name === "AudioVolumeDown") { changeVolume(-1); ev.preventDefault(); return; }
      if (vk === 173 || vk === 449 || name === "AudioVolumeMute") { changeVolume(0); ev.preventDefault(); return; }
    }
    var k = ev.keyCode;
    if (comboKey(k)) { openXtream(); ev.preventDefault(); return; }
    var tag = (ev.target && ev.target.tagName) || "";
    var typing = tag === "INPUT" || tag === "TEXTAREA";
    // While typing only the arrows up and down (to move between fields) and the remote's Back leave the field.
    if (typing && k !== 38 && k !== 40 && k !== 27 && k !== 461 && k !== 10009) return;

    if (BACK[k] && kidsMode() && (state.view === "kids" || state.view === "")) {
      if (!ev.repeat) backDown();
      ev.preventDefault();
      return; // the short press acts on key up
    }

    // An operator's message: OK presses the button in focus (OK first), left and right move between OK and Atrás,
    // Back closes; any other key closes a banner and goes on (zapping is never held).
    if (msgs.on && !typing) {
      var card = msgs.on.m.kind !== "banner";
      if (k === 13) {
        if (card && document.activeElement === $("msg-close")) closeMessage(true);
        else messageOK();
        ev.preventDefault();
        return;
      }
      if (BACK[k]) { closeMessage(true); ev.preventDefault(); return; }
      if (card && (k === 37 || k === 39 || k === 38 || k === 40)) { moveFocus($("msg"), k === 37 || k === 38 ? -1 : 1); ev.preventDefault(); return; }
      if (card) { ev.preventDefault(); return; }
      closeMessage(true);
    }

    if (!$("remind").hidden) {
      if (BACK[k]) { closeRemind(); ev.preventDefault(); }
      else if (k === 37 || k === 39) { moveFocus($("remind"), k === 37 ? -1 : 1); ev.preventDefault(); }
      return;
    }

    if (((k >= 48 && k <= 57) || (k >= 96 && k <= 105)) && state.view !== "pin" && !kidsMode()) {
      if (state.view && state.view !== "guide" && state.view !== "notice") return;
      dialDigit(String(k >= 96 ? k - 96 : k - 48));
      ev.preventDefault();
      return;
    }

    switch (state.view) {
      case "radio":
        radioKey(ev, k);
        return;
      case "net":
        if (k === 37 || k === 38) moveFocus($("net"), -1);
        else if (k === 39 || k === 40) moveFocus($("net"), 1);
        else if (BACK[k]) openSettings("Prueba de red");
        else return;
        ev.preventDefault();
        return;
      case "boot":
      case "pay":
      case "notice":
        if (k === 37 || k === 38) moveFocus($(state.view), -1);
        else if (k === 39 || k === 40) moveFocus($(state.view), 1);
        else if (BACK[k] && state.view === "pay" && state.payAccount) openSettings("Mi cuenta");
        else if (BACK[k] && state.view === "pay" && state.payReminder) show("");
        else return;
        ev.preventDefault();
        return;
      case "login":
        if (k === 38) moveFocus($("login"), -1);
        else if (k === 40) moveFocus($("login"), 1);
        else if (BACK[k]) $("login-back").click();
        else return;
        ev.preventDefault();
        return;
      case "xtream":
        // With the server list open, ▲ ▼ stay in it and Atrás closes it.
        var drop = $("xt-drop").hidden ? null : $("xt-drop");
        if (drop && k === 38) moveFocus(drop, -1);
        else if (drop && k === 40) moveFocus(drop, 1);
        else if (drop && BACK[k]) closeServers(true);
        else if (k === 38) moveFocus($("xtream"), -1);
        else if (k === 40) moveFocus($("xtream"), 1);
        else if (BACK[k]) $("xt-back").click();
        else return;
        ev.preventDefault();
        return;
      case "guide":
        var n = state.channels.length;
        if (state.dayFocus && (k === 38 || k === 40 || k === 37 || k === 39 || k === 13)) {
          var dc = state.channels[state.guideSel], days = dc ? dayLists(dc.key) || [] : [];
          if (k === 37 && state.dayOff === 0) state.dayFocus = false;
          else if (k === 37) { state.dayOff--; state.daySel = 0; }
          else if (k === 39 && state.dayOff < days.length - 1) { state.dayOff++; state.daySel = 0; }
          else if (k === 38 || k === 40) state.daySel = Math.max(0, state.daySel + (k === 40 ? 1 : -1));
          else if (k === 13) {
            var dp = dayPicked();
            if (!dp || !dp.start || dp.start <= Date.now() / 1000) { tune(state.guideSel); ev.preventDefault(); return; }
            var on = toggleReminder(dc.key, dp);
            $("guide-hint").textContent = on ? "Listo: le avisamos a las " + hhmm(dp.start) + " (" + dayName(dp.start).toLowerCase() + ")" : "Aviso quitado";
            renderDay();
            ev.preventDefault();
            return;
          }
          renderGuide();
          ev.preventDefault();
          return;
        }
        if (k === 39) { state.dayFocus = true; state.daySel = 0; state.dayOff = 0; }
        else if (k === 38) state.guideSel = Math.max(0, state.guideSel - 1);
        else if (k === 40) state.guideSel = Math.min(n - 1, state.guideSel + 1);
        else if (k === 33) state.guideSel = Math.max(0, state.guideSel - GUIDE_ROWS);
        else if (k === 34) state.guideSel = Math.min(n - 1, state.guideSel + GUIDE_ROWS);
        else if (k === 13) { tune(state.guideSel); ev.preventDefault(); return; }
        else if (BACK[k] || GUIDE[k]) {
          show("");
          var cur = state.channels[state.current];
          if (cur) banner(cur, "");
          ev.preventDefault();
          return;
        } else return;
        renderGuide();
        ev.preventDefault();
        return;
      case "quick":
        var qn = quickRows().length;
        if (k === 38) state.quickSel = Math.max(0, state.quickSel - 1);
        else if (k === 40) state.quickSel = Math.min(qn - 1, state.quickSel + 1);
        else if (k === 37) { quickStep(-1); ev.preventDefault(); return; }
        else if (k === 39 || k === 13) { quickStep(1); ev.preventDefault(); return; }
        else if (BACK[k] || k === 79 || k === 10135 || k === 82) { closeQuick(); ev.preventDefault(); return; }
        else return;
        renderQuick();
        ev.preventDefault();
        return;
      case "settings":
        var sn = settingRows().length;
        if (k === 38) state.settingsSel = Math.max(0, state.settingsSel - 1);
        else if (k === 40) state.settingsSel = Math.min(sn - 1, state.settingsSel + 1);
        else if (k === 37) { settingStep(-1); ev.preventDefault(); return; }
        else if (k === 39 || k === 13) { settingStep(1); ev.preventDefault(); return; }
        else if (BACK[k] || k === 77 || k === 406) { closeSettings(); ev.preventDefault(); return; }
        else return;
        renderSettings();
        ev.preventDefault();
        return;
      case "pin":
        var ps = state.pin ? state.pin.sel : 0;
        if (k >= 48 && k <= 57) pinKey(String(k - 48));
        else if (k >= 96 && k <= 105) pinKey(String(k - 96));
        else if (k === 37 && ps % 3 > 0) state.pin.sel = ps - 1;
        else if (k === 39 && ps % 3 < 2) state.pin.sel = ps + 1;
        else if (k === 38 && ps >= 3) state.pin.sel = ps - 3;
        else if (k === 40 && ps < 9) state.pin.sel = ps + 3;
        else if (k === 13) pinKey(PIN_KEYS[ps]);
        else if (k === 8) pinKey("⌫"); // a keyboard's Backspace erases a number; Back and Escape cancel
        else if (BACK[k]) { cancelPin(); ev.preventDefault(); return; }
        else return;
        if (state.pin) renderPin($("pin-error").textContent);
        ev.preventDefault();
        return;
      case "bed":
        if (k === 13) openPin(state.rest === "time" ? "time" : "bed", state.rest === "time" ? addTime : bedUnlock);
        ev.preventDefault();
        return;
      case "kidsedit":
        var en = kidsEditRows().length;
        if (k === 38) state.kidsEditSel = Math.max(0, state.kidsEditSel - 1);
        else if (k === 40) state.kidsEditSel = Math.min(en - 1, state.kidsEditSel + 1);
        else if (k === 33) state.kidsEditSel = Math.max(0, state.kidsEditSel - 8);
        else if (k === 34) state.kidsEditSel = Math.min(en - 1, state.kidsEditSel + 8);
        else if (k === 37 || k === 39 || k === 13) { kidsEditStep(1); ev.preventDefault(); return; }
        else if (BACK[k]) { openSettings("Canales para niños"); ev.preventDefault(); return; }
        else return;
        renderKidsEdit();
        ev.preventDefault();
        return;
      case "kids":
        var kl = kidsList(), kn = kl.length;
        // -1 is «Salir del modo niños», above the first row of tiles; -2 the Radio beside it, when there is one.
        if (state.kidsSel < 0) {
          if (k === 13 && state.kidsSel === -2) { openRadio(); ev.preventDefault(); return; }
          if (k === 13) { askLeaveKids(); ev.preventDefault(); return; }
          if (k === 40 && kn) state.kidsSel = 0;
          else if (k === 37 && !$("kids-radio").hidden) state.kidsSel = -2;
          else if (k === 39) state.kidsSel = -1;
          else if (k !== 38 && k !== 37) return;
        } else if (k === 37) state.kidsSel = Math.max(0, state.kidsSel - 1);
        else if (k === 39) state.kidsSel = Math.min(kn - 1, state.kidsSel + 1);
        else if (k === 38) state.kidsSel = state.kidsSel % 6 < 3 ? -1 : state.kidsSel - 3;
        else if (k === 40) state.kidsSel = Math.min(kn - 1, state.kidsSel + 3);
        else if (k === 13) { if (kn) tune(kl[state.kidsSel]); ev.preventDefault(); return; }
        else return;
        renderKids();
        ev.preventDefault();
        return;
    }

    // The operator's channel during a cut: one channel, nothing to zap or set; OK or Back goes to how to pay.
    if (state.cutWatching && !state.view) {
      if (BACK[k] || k === 13) leaveCutChannel(true);
      ev.preventDefault();
      return;
    }

    // Kids mode over the picture: up and down through the kids' channels, OK or the arrows to their tiles; no
    // guide, list, Opciones or Ajustes (those are the grown-ups', after the PIN).
    if (kidsMode() && !state.view) {
      if (k === 38 || k === 33 || k === 427) kidsStep(1);
      else if (k === 40 || k === 34 || k === 428) kidsStep(-1);
      else if (k === 13 || k === 37 || k === 39 || GUIDE[k] || k === 406 || k === 77 || k === 79 || k === 10135 || k === 82) showKids();
      else if (k === 73 || k === 457) { var kc = state.channels[state.current]; if (kc) banner(kc, ""); }
      else return;
      ev.preventDefault();
      return;
    }

    // Colour keys, and letters on a keyboard: blue/m Ajustes, green/a audio, red/c subtitles, yellow guide.
    if ((k === 406 || k === 77) && !state.view) { closeList(true); openSettings(); ev.preventDefault(); return; }
    // o, the Samsung Tools key and the Android Menu key: Opciones over the picture.
    if ((k === 79 || k === 10135 || k === 82) && !state.view) { openQuick(); ev.preventDefault(); return; }
    if (k === 405 && !state.view) { closeList(true); openGuide(); ev.preventDefault(); return; }
    if ((k === 404 || k === 65) && !state.view) { cycleAudio(); ev.preventDefault(); return; }
    if ((k === 403 || k === 67) && !state.view) {
      state.prefs.subs = !state.prefs.subs;
      savePrefs();
      applySubs();
      var cur = state.channels[state.current];
      if (cur) banner(cur, state.prefs.subs ? (captionTracks().length ? "Subtítulos encendidos" : "Subtítulos encendidos · este canal no trae") : "Subtítulos apagados");
      if (cur) state.bannerTimer = setTimeout(function () { $("banner").hidden = true; }, 3000);
      ev.preventDefault();
      return;
    }

    if (!$("list").hidden) {
      listKey(ev, k);
      return;
    }
    if (k === 38 || k === 33 || k === 427) tune(state.current + 1); // up, page up, ChannelUp
    else if (k === 40 || k === 34 || k === 428) tune(state.current - 1);
    else if (k === 13 || k === 39) openList();
    else if (k === 37 || GUIDE[k]) openGuide();
    else if (BACK[k]) {
      if (state.prev >= 0 && state.prev !== state.current) tune(state.prev);
    } else if (k === 73 || k === 457) { // i, Info
      var ch = state.channels[state.current];
      if (ch) banner(ch, "");
    } else return;
    ev.preventDefault();
  });

  // cycleAudio plays the channel in its next language and remembers it for that channel.
  function cycleAudio() {
    var ch = state.channels[state.current];
    if (!ch || !ch.audio || ch.audio.length < 2) {
      if (ch) banner(ch, "Este canal tiene un solo audio");
      if (ch) state.bannerTimer = setTimeout(function () { $("banner").hidden = true; }, 3000);
      return;
    }
    var at = ch.audio.indexOf(audioOf(ch));
    state.prefs.audioBy[ch.key] = ch.audio[(at + 1) % ch.audio.length];
    savePrefs();
    tune(state.current);
  }

  function listKey(ev, k) {
    var idx = visible();
    if (state.listRow === "cats") {
      // The row in the remote's order: Favoritos, the door to Ajustes, then Todos and the other categories.
      var cats = categories(), row = [0, -1];
      for (var c = 1; c < cats.length; c++) row.push(c);
      var cur = state.gearFocus ? -1 : catIndex(cats), p = row.indexOf(cur);
      if (k === 37 || k === 39) {
        var np = p + (k === 39 ? 1 : -1);
        if (np >= 0 && np < row.length) {
          state.gearFocus = row[np] === -1;
          if (state.gearFocus) renderList();
          else pickCategory(cats[row[np]].id);
        }
      } else if (k === 13 && cur === -1) { state.gearFocus = false; closeList(true); openSettings(); }
      else if (GUIDE[k]) { closeList(true); openGuide(); }
      else if (k === 40 || k === 13) { state.gearFocus = false; state.listRow = "tiles"; renderList(); }
      else if (BACK[k]) closeList();
      else if (k !== 38) return;
      ev.preventDefault();
      return;
    }
    if (k === 37) state.listSel = Math.max(0, state.listSel - 1);
    else if (k === 39) state.listSel = Math.min(idx.length - 1, state.listSel + 1);
    else if (k === 33) state.listSel = Math.max(0, state.listSel - TILES);
    else if (k === 34) state.listSel = Math.min(idx.length - 1, state.listSel + TILES);
    else if (k === 38) state.listRow = "cats";
    else if (k === 40 || GUIDE[k]) { closeList(true); openGuide(); ev.preventDefault(); return; }
    else if (k === 13) {
      ev.preventDefault();
      if (!idx.length || ev.repeat || okState.timer) return;
      // A long OK keeps the channel in ★ Favoritos; a short one tunes it (on key up).
      okState.held = false;
      okState.timer = setTimeout(function () {
        okState.held = true;
        okState.timer = 0;
        toggleFav(state.channels[idx[state.listSel]]);
      }, 700);
      return;
    } else if (BACK[k]) closeList();
    else return;
    ev.preventDefault();
    renderList();
  }

  document.addEventListener("keyup", function (ev) {
    var k = ev.keyCode;
    if (lock.timer || locked()) {
      if (k === 13) unlockHold(false);
      ev.preventDefault();
      return;
    }
    if (BACK[k] && kidsMode() && (state.view === "kids" || state.view === "")) {
      if (backUp() && state.view === "") showKids(); // a short Back goes back to the tiles
      ev.preventDefault();
      return;
    }
    if (k === 13 && !$("list").hidden && state.listRow === "tiles") {
      var pending = okState.timer;
      clearTimeout(okState.timer);
      okState.timer = 0;
      if (pending && !okState.held) {
        var idx = visible();
        if (idx.length) {
          closeList(true);
          tune(idx[state.listSel]);
        }
      }
      ev.preventDefault();
    }
  });

  video.volume = state.prefs.volume / 100;
  start();
})();
