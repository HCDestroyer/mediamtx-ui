// Nodo TV: the light web app of Nodo (browser, and later LG webOS and Samsung Tizen). It speaks the device API
// (/nodo/v1, described in /nodo/v1/openapi.yaml) and plays HLS: natively where the browser can (Safari, the TVs),
// with hls.js elsewhere. Plain ES2015 with promises, no build step, so older TV browsers run it as it is.
(function () {
  "use strict";

  var API = "/nodo/v1";
  var KEY_TOKEN = "nodo.tv.token";
  var KEY_INSTALL = "nodo.tv.install";
  var KEY_LAST = "nodo.tv.last";
  var APP_VERSION = "web-0.1";

  var $ = function (id) { return document.getElementById(id); };
  // Opened by the packaged app of a TV (?app=webos|tizen): the kind of device, and a way back to its launcher.
  var fromApp = (/[?&]app=(webos|tizen|tv)\b/.exec(location.search) || [])[1] || "";
  var kind = fromApp === "webos" || fromApp === "tizen" ? fromApp : /Web0S|webOS/i.test(navigator.userAgent) ? "webos" : /Tizen/i.test(navigator.userAgent) ? "tizen" : "navegador";
  Array.prototype.forEach.call(document.querySelectorAll(".change-server"), function (b) {
    b.hidden = !fromApp;
    b.addEventListener("click", function () { history.back(); });
  });
  var video = $("video");
  var state = {
    token: localStorage.getItem(KEY_TOKEN) || "",
    config: null,
    lineup: null,
    etag: "",
    channels: [],
    current: -1,
    hls: null,
    pollTimer: 0,
    refreshTimer: 0,
    bannerTimer: 0,
    dial: "",
    dialTimer: 0,
    listSel: 0,
    category: "",
    attempt: 0,
    guide: {}, // now and next by channel key, from /guia
    guideAt: 0,
    attached: 0, // the attempt whose source the video element plays
    loading: false,
  };

  // ---- the device API ----

  function call(method, path, body, headers) {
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
    var reg = { installId: installId(), kind: kind, model: navigator.userAgent.slice(0, 80), appVersion: APP_VERSION, tests: { hls: true } };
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
      showNotice("Sin conexión", e.message || "No se pudo conectar con el servidor.", "", start);
    });
  }

  function onStatus(st) {
    if (st.state !== "habilitado") {
      showPair(st);
      state.pollTimer = setTimeout(start, Math.max(3, st.pollSeconds || 5) * 1000);
      return;
    }
    $("pair").hidden = true;
    state.config = st.config || {};
    return loadLineup(true);
  }

  function showPair(st) {
    hideNotice();
    stop();
    $("pair").hidden = false;
    $("list").hidden = true;
    $("list-open").hidden = true;
    $("pair-code").textContent = st.code || "····-····";
  }

  $("pair-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    $("pair-error").textContent = "";
    call("POST", "/equipo/acceso", { username: $("pair-user").value.trim(), password: $("pair-pass").value }).then(function (r) {
      if (r.status === 200) {
        $("pair-pass").value = "";
        return onStatus(r.data);
      }
      throw problemOf(r, r.status === 401 ? "Usuario o contraseña incorrectos." : r.status === 429 ? "Demasiados intentos. Espere unos minutos." : "");
    }).catch(function (e) {
      $("pair-error").textContent = e.message;
    });
  });

  // ---- the lineup ----

  function loadLineup(play) {
    clearTimeout(state.refreshTimer);
    state.refreshTimer = setTimeout(function () { loadLineup(false); }, 10 * 60 * 1000);
    var headers = state.etag ? { "If-None-Match": state.etag } : {};
    return call("GET", "/canales", undefined, headers).then(function (r) {
      if (r.status === 401) return start();
      if (r.status === 304) return;
      if (r.status !== 200) throw problemOf(r, "No se pudo leer la lista de canales.");
      state.etag = r.headers.get("ETag") || "";
      state.lineup = r.data;
      state.channels = r.data.channels || [];
      fillCategories();
      if (!r.data.watch) return showAccount();
      if (state.channels.length === 0) {
        showNotice("Sin canales", "Su paquete todavía no tiene canales.", "", function () { loadLineup(true); });
        return;
      }
      $("list-open").hidden = false;
      if (play || state.current < 0) {
        hideNotice();
        tune(startIndex());
      } else if (state.current >= state.channels.length) {
        tune(0);
      }
    }).catch(function (e) {
      showNotice("Sin conexión", e.message, "", function () { loadLineup(true); });
    });
  }

  function startIndex() {
    var last = localStorage.getItem(KEY_LAST);
    var i;
    for (i = 0; last && i < state.channels.length; i++) if (state.channels[i].key === last) return i;
    var start = state.config && state.config.startChannel;
    for (i = 0; start && i < state.channels.length; i++) if (state.channels[i].id === start) return i;
    return 0;
  }

  function showAccount() {
    stop();
    $("list-open").hidden = true;
    call("GET", "/equipo/cuenta").then(function (r) {
      var a = r.data || {};
      var extra = "";
      if (a.balance) extra += "Saldo pendiente: <strong>" + esc(a.currency || "") + " " + esc(a.balance) + "</strong><br>";
      if (a.expiresAt) extra += "Vencimiento: " + esc(new Date(a.expiresAt * 1000).toLocaleDateString("es")) + "<br>"; // billed by Nodo itself
      if (a.paymentReference) extra += "Referencia de pago: " + esc(a.paymentReference) + "<br>";
      if (a.paymentLink && /^https:\/\//.test(a.paymentLink)) extra += '<a href="' + esc(a.paymentLink) + '" target="_blank" rel="noopener">Pagar en línea</a><br>';
      if (a.support) extra += "Soporte: " + esc(a.support);
      var titles = { pago: "Servicio suspendido", instalacion: "Instalación pendiente", sin_acceso: "Sin acceso", recordatorio: "Recordatorio de pago" };
      var texts = {
        pago: "Su servicio está suspendido por falta de pago. Al registrarse el pago, los canales vuelven solos.",
        instalacion: "Su servicio todavía no está activo.",
        sin_acceso: "Esta cuenta no tiene acceso a los canales.",
      };
      showNotice(titles[a.screen] || "Sin acceso", texts[a.screen] || "Esta cuenta no tiene acceso a los canales.", extra, function () { state.etag = ""; loadLineup(true); });
    }).catch(function () {
      showNotice("Sin acceso", "Esta cuenta no tiene acceso a los canales.", "", function () { state.etag = ""; loadLineup(true); });
    });
  }

  // ---- playing ----

  function hlsURL(ch) {
    for (var i = 0; i < ch.deliveries.length; i++) if (ch.deliveries[i].type === "hls") return ch.deliveries[i].url;
    return "";
  }

  function stop() {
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
    state.current = i;
    state.attempt++;
    var attempt = state.attempt;
    var ch = state.channels[i];
    localStorage.setItem(KEY_LAST, ch.key);
    state.loading = true;
    banner(ch, "Cargando…");
    hideNotice();
    renderList();
    var url = hlsURL(ch);
    if (!url) {
      showNotice(ch.name, "Este canal no se puede ver en este equipo.", "", null);
      return;
    }
    // Ask first: a refused stream answers with the message to show (screens in use, account cut, expired URL).
    fetch(url, { cache: "no-store" }).then(function (r) {
      if (attempt !== state.attempt) return;
      if (r.status === 401) {
        state.etag = "";
        return loadLineup(true); // the ticket expired: fresh URLs
      }
      if (!r.ok) {
        stop(); // the channel before must not keep playing under the message
        return r.text().then(function (t) {
          var d = {};
          try { d = JSON.parse(t); } catch (e) { d = {}; }
          if (d.code === "cuenta_sin_acceso") return showAccount();
          showNotice(ch.name, d.mensaje || (r.status === 503 ? "El canal no está disponible en este momento." : "No se pudo abrir el canal."), "", function () { tune(state.current); });
        });
      }
      attach(url, ch, attempt);
    }).catch(function () {
      if (attempt === state.attempt) showNotice(ch.name, "No se pudo conectar con el servidor.", "", function () { tune(state.current); });
    });
  }

  function attach(url, ch, attempt) {
    stop();
    state.attached = attempt;
    if (window.Hls && window.Hls.isSupported()) {
      var hls = new window.Hls({ enableWorker: false, lowLatencyMode: false, backBufferLength: 30 });
      state.hls = hls;
      hls.on(window.Hls.Events.ERROR, function (_, data) {
        if (!data.fatal || attempt !== state.attempt) return;
        if (data.type === window.Hls.ErrorTypes.MEDIA_ERROR) {
          hls.recoverMediaError();
          return;
        }
        var code = data.response && data.response.code;
        if (code === 401) {
          state.etag = "";
          loadLineup(true);
          return;
        }
        showNotice(ch.name, "Se perdió la señal del canal.", "", function () { tune(state.current); });
      });
      hls.loadSource(url);
      hls.attachMedia(video);
    } else if (video.canPlayType("application/vnd.apple.mpegurl")) {
      video.src = url; // Safari and the TVs play HLS themselves
    } else {
      showNotice(ch.name, "Este navegador no puede reproducir HLS.", "", null);
      return;
    }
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
      banner(ch, "");
    }
  }
  video.addEventListener("playing", shown);
  video.addEventListener("timeupdate", shown);

  // ---- what the viewer sees ----

  function esc(s) {
    return String(s).replace(/[&<>"']/g, function (c) { return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]; });
  }

  // ---- the guide: what each channel shows now and next ----

  function hhmm(unix) {
    var d = new Date(unix * 1000);
    return ("0" + d.getHours()).slice(-2) + ":" + ("0" + d.getMinutes()).slice(-2);
  }

  function nowOf(key) {
    var g = state.guide[key];
    if (!g) return null;
    var t = Date.now() / 1000;
    // An ended programme gives way to the next one until the guide comes again.
    if (g.now && g.now.end && t > g.now.end && g.next && g.next.start && t >= g.next.start) return { now: g.next, next: null };
    return g;
  }

  function loadGuide(force) {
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
    }).catch(function () {});
  }

  function fillGuide(ch) {
    var g = nowOf(ch.key);
    var now = $("banner-now");
    now.innerHTML = "";
    $("banner-next").textContent = "";
    if (!g) return;
    if (g.now) {
      var line = (g.now.start && g.now.end ? hhmm(g.now.start) + "–" + hhmm(g.now.end) + "  " : "") + g.now.title;
      now.appendChild(document.createTextNode(line));
      if (g.now.start && g.now.end > g.now.start) {
        var pct = Math.max(0, Math.min(100, (Date.now() / 1000 - g.now.start) * 100 / (g.now.end - g.now.start)));
        var bar = document.createElement("span");
        bar.className = "bar";
        var fill = document.createElement("i");
        fill.style.width = pct.toFixed(1) + "%"; // through the CSSOM: the page's CSP refuses style attributes
        bar.appendChild(fill);
        now.appendChild(bar);
      }
    }
    if (g.next) $("banner-next").textContent = "Después" + (g.next.start ? " " + hhmm(g.next.start) : "") + ": " + g.next.title;
  }

  function banner(ch, note) {
    $("banner-num").textContent = ch.num;
    $("banner-name").textContent = ch.name;
    fillGuide(ch);
    loadGuide(false);
    $("banner-state").textContent = note || "";
    var logo = $("banner-logo");
    if (ch.logo) {
      logo.src = ch.logo;
      logo.hidden = false;
    } else {
      logo.hidden = true;
    }
    $("banner").hidden = false;
    clearTimeout(state.bannerTimer);
    if (!note) state.bannerTimer = setTimeout(function () { $("banner").hidden = true; }, 4000);
  }

  var retryAction = null;
  function showNotice(title, text, extraHTML, retry) {
    $("notice-title").textContent = title;
    $("notice-text").textContent = text;
    $("notice-extra").innerHTML = extraHTML || "";
    retryAction = retry;
    $("notice-retry").hidden = !retry;
    $("notice").hidden = false;
    $("banner").hidden = true;
    if (retry) $("notice-retry").focus();
  }
  function hideNotice() {
    $("notice").hidden = true;
  }
  $("notice-retry").addEventListener("click", function () {
    hideNotice();
    if (retryAction) retryAction();
  });

  // ---- the channel list ----

  function fillCategories() {
    var sel = $("list-cat");
    var cats = (state.lineup && state.lineup.categories) || [];
    sel.innerHTML = '<option value="">Todas</option>' + cats.map(function (c) { return '<option value="' + c.id + '">' + esc(c.name) + "</option>"; }).join("");
    sel.value = state.category;
  }
  $("list-cat").addEventListener("change", function () {
    state.category = this.value;
    state.listSel = 0;
    renderList();
  });

  function visible() {
    var out = [];
    for (var i = 0; i < state.channels.length; i++) {
      if (!state.category || String(state.channels[i].category) === state.category) out.push(i);
    }
    return out;
  }

  function renderList() {
    var ul = $("list-items");
    var idx = visible();
    if (state.listSel >= idx.length) state.listSel = Math.max(0, idx.length - 1);
    ul.innerHTML = idx.map(function (i, pos) {
      var c = state.channels[i];
      var cls = (i === state.current ? "on " : "") + (pos === state.listSel ? "sel" : "");
      var logo = c.logo ? '<img src="' + esc(c.logo) + '" alt="">' : "";
      var g = nowOf(c.key);
      var now = g && g.now ? "<small>" + esc(g.now.title) + "</small>" : "";
      return '<li role="option" class="' + cls + '" data-i="' + i + '"><span class="n">' + c.num + "</span>" + logo + '<span class="t"><span>' + esc(c.name) + "</span>" + now + "</span></li>";
    }).join("");
    var sel = ul.querySelector(".sel");
    if (sel && !$("list").hidden) sel.scrollIntoView({ block: "nearest" });
  }
  $("list-items").addEventListener("click", function (ev) {
    var li = ev.target.closest("li");
    if (!li) return;
    closeList();
    tune(Number(li.getAttribute("data-i")));
  });

  function openList() {
    var idx = visible();
    state.listSel = Math.max(0, idx.indexOf(state.current));
    $("list").hidden = false;
    renderList();
    loadGuide(false);
  }
  function closeList() {
    $("list").hidden = true;
  }
  $("list-open").addEventListener("click", function () {
    if ($("list").hidden) openList(); else closeList();
  });

  // ---- remote control and keyboard ----

  function dialDigit(d) {
    state.dial = (state.dial + d).slice(-4);
    $("dial").textContent = state.dial;
    $("dial").hidden = false;
    clearTimeout(state.dialTimer);
    state.dialTimer = setTimeout(function () {
      var n = Number(state.dial);
      state.dial = "";
      $("dial").hidden = true;
      for (var i = 0; i < state.channels.length; i++) {
        if (state.channels[i].num === n) return tune(i);
      }
    }, 1500);
  }

  var BACK = { 8: true, 27: true, 461: true, 10009: true }; // Backspace, Escape, webOS Back, Tizen Return
  document.addEventListener("keydown", function (ev) {
    if (video.muted) video.muted = false; // the first key gives the sound back
    var tag = (ev.target && ev.target.tagName) || "";
    if (tag === "INPUT" || tag === "SELECT") return;
    if (!$("pair").hidden || !$("notice").hidden) return;
    var k = ev.keyCode;
    if ((k >= 48 && k <= 57) || (k >= 96 && k <= 105)) {
      dialDigit(String(k >= 96 ? k - 96 : k - 48));
      ev.preventDefault();
      return;
    }
    var listOpen = !$("list").hidden;
    if (listOpen) {
      var idx = visible();
      if (k === 38) state.listSel = Math.max(0, state.listSel - 1);
      else if (k === 40) state.listSel = Math.min(idx.length - 1, state.listSel + 1);
      else if (k === 33) state.listSel = Math.max(0, state.listSel - 8);
      else if (k === 34) state.listSel = Math.min(idx.length - 1, state.listSel + 8);
      else if (k === 13) {
        closeList();
        if (idx.length) tune(idx[state.listSel]);
      } else if (BACK[k] || k === 37) closeList();
      else return;
      ev.preventDefault();
      renderList();
      return;
    }
    if (k === 38 || k === 33 || k === 427) tune(state.current + 1); // up, page up, ChannelUp
    else if (k === 40 || k === 34 || k === 428) tune(state.current - 1);
    else if (k === 13) openList();
    else if (k === 73) { var ch = state.channels[state.current]; if (ch) banner(ch, ""); } // i: info
    else return;
    ev.preventDefault();
  });

  start();
})();
