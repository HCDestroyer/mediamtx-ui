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

