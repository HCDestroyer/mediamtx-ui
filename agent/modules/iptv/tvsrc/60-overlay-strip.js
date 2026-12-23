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

