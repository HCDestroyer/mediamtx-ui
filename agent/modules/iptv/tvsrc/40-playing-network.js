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

