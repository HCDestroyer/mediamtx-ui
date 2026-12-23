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

