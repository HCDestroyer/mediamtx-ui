// The launcher of the packaged TV app (LG webOS, Samsung Tizen): it asks for the Nodo server once, remembers it and
// opens the server's Nodo TV. Plain ES5 so the oldest TV browsers run it.
(function () {
  "use strict";
  var KEY = "nodo.server";
  var $ = function (id) { return document.getElementById(id); };
  var timer = 0;

  // "10.0.0.1:8080", "nodo.ejemplo" or a full URL, to the base URL of the server.
  function normalize(s) {
    s = String(s || "").trim().replace(/\/+$/, "");
    if (!s) return "";
    if (!/^https?:\/\//i.test(s)) s = "http://" + s;
    if (!/^https?:\/\/[A-Za-z0-9.\-\[\]:]+$/.test(s)) return "";
    return s;
  }

  var platform = window.tizen ? "tizen" : /Web0S|webOS/i.test(navigator.userAgent) ? "webos" : "tv";

  // The launcher stays in the history: "Cambiar servidor" in Nodo TV goes back here.
  function open(base) {
    sessionStorage.setItem("nodo.left", "1");
    location.href = base + "/tv/?app=" + platform;
  }

  function ask(message) {
    clearTimeout(timer);
    document.removeEventListener("keydown", change);
    $("connecting").hidden = true;
    $("form").hidden = false;
    $("server").value = (localStorage.getItem(KEY) || "").replace(/^http:\/\//, "");
    $("error").textContent = message || "";
    $("server").focus();
  }

  function change(ev) {
    ev.preventDefault();
    ask("");
  }

  $("form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var base = normalize($("server").value);
    if (!base) {
      $("error").textContent = "Escriba la dirección como 10.0.0.1:8080.";
      return;
    }
    localStorage.setItem(KEY, base);
    open(base);
  });

  // Samsung: the number and channel keys reach an app only once registered. They are registered here, where the
  // tizen object exists; whether they still arrive on the server's page is to be checked on a real TV (arrows, OK and
  // Back always do).
  try {
    if (window.tizen && tizen.tvinputdevice) {
      tizen.tvinputdevice.registerKeyBatch(["0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "ChannelUp", "ChannelDown", "Info"]);
    }
  } catch (e) { /* an older model: arrows, OK and Back still work */ }

  var saved = normalize(localStorage.getItem(KEY));
  // Back from Nodo TV (this session already opened it): the viewer wants another server.
  if (saved && !sessionStorage.getItem("nodo.left")) {
    $("server-name").textContent = saved.replace(/^https?:\/\//, "");
    $("connecting").hidden = false;
    document.addEventListener("keydown", change);
    timer = setTimeout(function () { open(saved); }, 2500);
  } else {
    ask("");
  }
})();
