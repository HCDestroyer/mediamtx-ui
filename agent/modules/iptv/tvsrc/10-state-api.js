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

