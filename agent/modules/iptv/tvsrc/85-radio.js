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

