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

