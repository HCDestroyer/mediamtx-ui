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
