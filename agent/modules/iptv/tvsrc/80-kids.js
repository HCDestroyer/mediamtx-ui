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

