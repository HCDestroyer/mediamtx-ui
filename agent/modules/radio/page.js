(function () {
  "use strict";
  const $ = (id) => document.getElementById(id);
  const root = document.body.dataset.root;
  const mini = document.body.classList.contains("mini");
  const audio = new Audio();
  audio.preload = "none";
  let state = JSON.parse($("data").textContent);
  let want = false; // the listener asked for sound
  let path = ""; // what the player has open
  let tries = 0;
  let retry = 0;
  let moved = 0; // when the sound last moved forward
  let last = -1;

  const store = {
    get(k) { try { return localStorage.getItem("nodo-radio-" + k); } catch { return null; } },
    set(k, v) { try { localStorage.setItem("nodo-radio-" + k, v); } catch { /* a frame of another website may not keep anything */ } },
  };
  // Safari follows HLS by itself, from one network to another and with the phone locked; the rest take the stream.
  const apple = /apple/i.test(navigator.vendor) && audio.canPlayType("application/vnd.apple.mpegurl") !== "";
  const me = Array.from(crypto.getRandomValues(new Uint8Array(16)), (n) => (n % 36).toString(36)).join("");
  let hlsFailed = false; // then the plain stream takes over, until the listener starts again
  const hls = () => (apple && state.hls && !hlsFailed ? [{ path: state.hls, name: "Automática" }] : []);
  const playable = () => hls().concat(state.streams.filter((s) => !s.type || audio.canPlayType(s.type) !== ""));
  const chosen = () => {
    const list = playable();
    return list.find((s) => s.path === store.get("quality")) || list[0];
  };

  function open() {
    const s = chosen();
    if (!s) return;
    clearTimeout(retry);
    retry = 0;
    path = s.path;
    last = -1;
    moved = Date.now();
    audio.src = root + path.slice(1) + (path === state.hls ? "?s=" + me : "");
    audio.play().catch((e) => {
      if (e.name === "NotAllowedError") stop();
      else if (e.name !== "AbortError") again();
    });
  }
  function again() {
    if (!want || retry) return;
    if (path === state.hls && state.onAir) hlsFailed = true;
    const wait = [1, 2, 5, 10][Math.min(tries++, 3)] * 1000;
    retry = setTimeout(() => {
      retry = 0;
      if (want && state.onAir) open();
      else if (want) again();
    }, wait);
    draw();
  }
  function start() {
    want = true;
    tries = 0;
    hlsFailed = false;
    open();
    draw();
  }
  // Stopping closes the connection: a live radio goes on without the listener, it is not paused.
  function stop() {
    want = false;
    path = "";
    clearTimeout(retry);
    retry = 0;
    audio.removeAttribute("src");
    audio.load();
    draw();
  }

  function draw() {
    const sounding = want && !audio.paused && audio.readyState > 2 && !retry;
    const can = playable().length > 0;
    const b = $("play");
    b.disabled = !want && !(state.onAir && can);
    b.classList.toggle("on", want);
    b.classList.toggle("wait", want && !sounding);
    b.setAttribute("aria-label", want ? "Detener" : "Escuchar");
    document.body.classList.toggle("playing", sounding);
    const text = !state.onAir ? (want ? "Fuera del aire. Vuelve sola en cuanto regrese la señal." : "Fuera del aire en este momento")
      : !can ? "Este navegador no puede reproducir la emisora"
      : want && !sounding ? "Conectando…"
      : state.title ? "Ahora suena" : "En vivo";
    const st = $("state");
    if (st.textContent !== text) st.textContent = text;
    st.classList.toggle("alert", !state.onAir || !can || (want && !sounding));
    const title = state.onAir ? state.title || "" : "";
    if ($("title").textContent !== title) $("title").textContent = title;
    document.title = sounding && title ? title + " · " + state.name : state.name;
    if (!mini) songs();
    qualities();
    media(title);
  }
  function songs() {
    const box = $("songsBox");
    if (!box) return;
    box.hidden = !state.songs.length;
    $("songs").replaceChildren(...state.songs.slice(0, 8).map((s) => {
      const li = document.createElement("li");
      const time = document.createElement("time");
      const at = new Date(s.at);
      time.dateTime = s.at;
      time.textContent = at.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
      const name = document.createElement("span");
      name.textContent = s.title;
      li.append(time, name);
      return li;
    }));
  }
  let shown = "";
  function qualities() {
    const list = playable();
    const key = JSON.stringify(list);
    if (key === shown) return;
    shown = key;
    $("qualityBox").hidden = list.length < 2;
    $("quality").replaceChildren(...list.map((s) => new Option(s.name || s.path, s.path)));
    const c = chosen();
    if (c) $("quality").value = c.path;
    const ext = $("external");
    if (ext && c) ext.href = root + (c.path === state.hls ? c.path.slice(1) : c.path.slice(1) + ".m3u");
    if (ext) ext.hidden = !c;
  }
  function media(title) {
    if (!("mediaSession" in navigator)) return;
    const cut = title.indexOf(" - ");
    const logo = $("logo");
    navigator.mediaSession.metadata = new MediaMetadata({
      title: cut > 0 ? title.slice(cut + 3) : title || state.name,
      artist: cut > 0 ? title.slice(0, cut) : title ? state.name : "En vivo",
      album: state.name,
      artwork: logo ? [{ src: logo.src }] : [],
    });
    navigator.mediaSession.playbackState = want ? "playing" : "paused";
  }

  async function ask() {
    if (document.hidden && !want) return;
    try {
      const res = await fetch(root + "escuchar/" + encodeURIComponent(document.body.dataset.id) + "/datos");
      if (!res.ok) return;
      const was = state.onAir;
      const next = await res.json();
      // With HLS the sound comes some seconds after the air, and the title waits for it.
      if (want && path === state.hls && next.title !== state.title && was && next.onAir) {
        const title = next.title;
        next.title = state.title;
        setTimeout(() => { if (state.onAir) { state.title = title; draw(); } }, late());
      }
      state = next;
      // Back on the air, or a new address for the audio: join at once.
      if (want && state.onAir && ((!was && (audio.error || retry)) || !playable().some((s) => s.path === path))) {
        tries = 0;
        open();
      }
      draw();
    } catch { /* the network is away: the next one tells */ }
  }

  function late() {
    const from = audio.getStartDate ? audio.getStartDate().getTime() : NaN;
    const ms = Date.now() - from - audio.currentTime * 1000;
    return ms > 0 && ms < 60000 ? ms : 15000;
  }

  $("play").addEventListener("click", () => (want ? stop() : start()));
  for (const e of ["playing", "waiting", "pause", "canplay"]) audio.addEventListener(e, draw);
  audio.addEventListener("playing", () => { tries = 0; });
  for (const e of ["error", "ended"]) audio.addEventListener(e, () => { if (audio.getAttribute("src")) again(); });
  setInterval(() => {
    if (!want || retry) return;
    if (audio.currentTime !== last) {
      last = audio.currentTime;
      moved = Date.now();
    } else if (Date.now() - moved > 12000) again(); // connected, but no sound comes
  }, 2000);

  const volume = $("volume");
  const loud = Number(store.get("volume") ?? 100);
  volume.value = String(loud >= 0 && loud <= 100 ? loud : 100);
  audio.volume = volume.value / 100;
  // Phones keep the volume to their own buttons: the slider would do nothing.
  audio.volume = 0.5;
  $("volumeBox").hidden = audio.volume !== 0.5;
  audio.volume = volume.value / 100;
  volume.addEventListener("input", () => { audio.volume = volume.value / 100; store.set("volume", volume.value); });
  $("quality").addEventListener("change", (e) => {
    store.set("quality", e.target.value);
    shown = "";
    if (want) start();
    else draw();
  });

  const share = $("share");
  if (share) share.addEventListener("click", async () => {
    const url = location.href;
    try {
      if (navigator.share) await navigator.share({ title: state.name, url });
      else {
        await copy(url);
        share.textContent = "Enlace copiado";
        setTimeout(() => { share.textContent = "Compartir"; }, 2500);
      }
    } catch { /* closed without sharing */ }
  });
  async function copy(text) {
    if (navigator.clipboard) return navigator.clipboard.writeText(text);
    const t = document.createElement("textarea"); // over plain http there is no clipboard
    t.value = text;
    document.body.append(t);
    t.select();
    document.execCommand("copy");
    t.remove();
  }

  if ("mediaSession" in navigator) {
    for (const [a, f] of [["play", start], ["pause", stop], ["stop", stop]]) {
      try { navigator.mediaSession.setActionHandler(a, f); } catch { /* not in this browser */ }
    }
  }
  document.addEventListener("visibilitychange", () => { if (!document.hidden) void ask(); });
  setInterval(ask, 15000);
  draw();
})();
