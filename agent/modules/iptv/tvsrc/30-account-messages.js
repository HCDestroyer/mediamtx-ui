  // ---- the account: Pago, and the reminder ----

  function money(a) {
    if (!a.balance) return "";
    var sym = { GTQ: "Q", USD: "US$", MXN: "$", EUR: "€" }[a.currency];
    return sym ? sym + (sym.length > 1 ? " " : "") + a.balance : (a.currency ? a.currency + " " : "") + a.balance;
  }

  function dueOf(a) {
    var dates = (a.invoices || []).map(function (i) { return i.dueDate; }).filter(Boolean).sort();
    var d = null;
    var m = dates.length ? /^(\d{4})-(\d{2})-(\d{2})/.exec(dates[0]) : null;
    if (m) d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
    else if (a.expiresAt) d = new Date(a.expiresAt * 1000); // billed by Nodo itself
    if (!d) return null;
    var end = new Date(d.getFullYear(), d.getMonth(), d.getDate() + 1);
    return { text: d.toLocaleDateString("es", { day: "numeric", month: "long" }), past: Date.now() >= end.getTime() };
  }

  function statement() {
    return call("GET", "/equipo/cuenta").then(function (r) { return r.data || {}; });
  }

  function showAccount() {
    stop();
    var again = function () { state.etag = ""; loadLineup(true); };
    statement().then(function (a) {
      if (a.support) state.support = a.support;
      if (a.screen === "pago") return showPay(a, false);
      var texts = {
        instalacion: ["Su TV se está preparando", "Su servicio todavía no está activo. En cuanto el operador lo active, los canales aparecen solos."],
        sin_acceso: ["Este equipo no tiene canales", "La cuenta de este equipo no tiene acceso a los canales."],
      };
      var t = texts[a.screen] || texts.sin_acceso;
      showNotice({ kind: a.screen === "instalacion" ? "signal" : "blocked", title: t[0], text: t[1], retry: again, quiet: true });
    }).catch(function () {
      showNotice({ kind: "blocked", title: "Este equipo no tiene canales", text: "La cuenta de este equipo no tiene acceso a los canales.", retry: again, quiet: true });
    });
  }

  function fact(label, value, gold) {
    var d = el("div");
    d.appendChild(el("span", "", label));
    d.appendChild(el("b", gold ? "gold" : "", value));
    return d;
  }

  // showPay is the payment screen: the service paused (stopped), or how to pay a reminder (watching goes on behind).
  // fromReminder is true for a reminder, "account" for Mi cuenta (from Ajustes: the statement and signing out),
  // false for a paused service.
  function showPay(a, fromReminder) {
    var account = fromReminder === "account";
    state.payAccount = account;
    $("pay-pause").hidden = Boolean(fromReminder);
    $("pay-title").textContent = account ? "Mi cuenta" : fromReminder ? "Así puede pagar" : "Su servicio está en pausa";
    $("pay-text").textContent = account
      ? (a.balance ? "Tiene un saldo pendiente. Así puede pagarlo:" : a.unavailable ? "Ahora no se pudo consultar el saldo. Pruebe en un rato." : "Está al día. ¡Gracias!")
      : fromReminder
      ? "Sus canales siguen activos. Pague cuando pueda y el aviso deja de aparecer."
      : "Para volver a ver sus canales, pague el saldo pendiente. En cuanto se registre el pago, la TV vuelve sola.";
    var facts = $("pay-facts");
    facts.innerHTML = "";
    if (account) {
      var acc = state.account || {};
      if (acc.name || acc.user) facts.appendChild(fact("Abonado", acc.name ? acc.name + (acc.user ? " (" + acc.user + ")" : "") : acc.user));
      var states = { activo: acc.overdue ? "Activo · pago pendiente" : "Activo", corte: "En pausa por pago", pendiente: "Por activar", baja: "De baja" };
      if (acc.state) facts.appendChild(fact("Servicio", states[acc.state] || acc.state));
      if (!a.balance && !a.unavailable) facts.appendChild(fact("Saldo", "Sin saldo pendiente"));
    }
    if (a.balance) facts.appendChild(fact("Saldo pendiente", money(a), true));
    var due = dueOf(a);
    if (due) facts.appendChild(fact(account && !a.balance ? "Servicio hasta" : due.past ? "Venció el" : "Vence el", due.text));
    if (account) {
      (a.invoices || []).slice(0, 3).forEach(function (i) {
        facts.appendChild(fact("Factura " + (i.number || ""), (i.total || "") + (i.dueDate ? " · vence " + i.dueDate.slice(0, 10) : "")));
      });
      if (a.stale && a.updatedAt) facts.appendChild(fact("Consultado", new Date(a.updatedAt * 1000).toLocaleString("es", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" })));
    }
    $("pay-instr").textContent = a.instructions || "";
    $("pay-instr").hidden = !a.instructions;
    var accts = $("pay-accounts");
    accts.innerHTML = "";
    (a.accounts || []).slice(0, 4).forEach(function (x) {
      var row = el("div", "acct");
      row.appendChild(el("span", "bank", x.bank + (x.kind ? " · " + x.kind : "")));
      row.appendChild(el("b", "", x.number));
      if (x.holder) row.appendChild(el("span", "holder", "A nombre de " + x.holder));
      accts.appendChild(row);
    });
    accts.className = "accounts" + ((a.accounts || []).length > 2 ? " two" : "");
    accts.hidden = !accts.firstChild;
    var oldCard = $("pay-card");
    oldCard.parentNode.replaceChild(payCard(a), oldCard);
    $("pay-check").textContent = account ? "Volver" : fromReminder ? "Volver a la TV" : "Ya pagué: comprobar";
    // A cut subscriber may still watch the operator's channel, when the operator set one.
    var operator = !account && !fromReminder && state.lineup && state.lineup.cut && state.channels.length ? state.channels[0] : null;
    $("pay-operator").hidden = !operator;
    if (operator) $("pay-operator").textContent = "Ver " + operator.name;
    state.payReminder = Boolean(fromReminder);
    disarmLogout();
    $("pay-logout").hidden = !account || (state.account && state.account.kind === "sitio");
    show("pay");
    $("pay-check").focus();
    if (!fromReminder) {
      clearTimeout(state.pollTimer);
      state.pollTimer = setTimeout(function () { if (state.view === "pay") { state.etag = ""; loadLineup(true); } }, 60000);
    }
  }
  // payCard is the light card of the payment screen: a QR to pay from the phone, the payment reference, the phone.
  function payCard(a) {
    var card = el("div", "pay-card");
    card.id = "pay-card";
    var link = a.paymentLink && /^https:\/\//.test(a.paymentLink) ? a.paymentLink : "";
    var qr = a.qrImage && /^data:image\/(png|jpeg|webp);base64,/.test(a.qrImage) ? a.qrImage : a.qr ? qrPicture(a.qr) : "";
    if (qr) {
      card.appendChild(el("h2", "", "Pague desde su teléfono"));
      var img = el("img", "qr");
      img.alt = "Código QR de pago";
      img.src = qr;
      card.appendChild(img);
      if (a.qr && a.qr === link) card.appendChild(el("p", "small", link.replace(/^https:\/\//, "")));
    } else if (link) {
      card.appendChild(el("h2", "", "Pague en línea"));
      card.appendChild(el("p", "", link.replace(/^https:\/\//, "")));
    }
    if (a.paymentReference) {
      card.appendChild(el(qr ? "p" : "h2", "", qr ? "Su referencia de pago" : "Su referencia de pago"));
      card.appendChild(el("div", "ref", a.paymentReference));
    }
    if (!qr && !link && !a.paymentReference && state.support) {
      card.appendChild(el("h2", "", "¿Cómo pago?"));
      card.appendChild(el("p", "", "Llame y le decimos dónde pagar"));
      card.appendChild(el("div", "ref", state.support));
    } else if (state.support) {
      card.appendChild(el("span", "help", "¿Dudas? " + state.support));
    }
    card.hidden = !card.firstChild;
    return card;
  }

  // qrPicture draws text as a QR code (qrcode.js, MIT), as a picture the CSP lets in (data:).
  function qrPicture(text) {
    try {
      var q = window.qrcode(0, "M");
      window.qrcode.stringToBytes = window.qrcode.stringToBytesFuncs["UTF-8"];
      q.addData(text, "Byte");
      q.make();
      return q.createDataURL(8, 2);
    } catch (e) {
      return "";
    }
  }

  // watchCutChannel plays the operator's channel from the payment screen; Back or OK goes back to it.
  function watchCutChannel() {
    if (!state.channels.length) return;
    state.cutWatching = true;
    clearTimeout(state.pollTimer);
    show("");
    $("cut-ribbon").hidden = false;
    tune(0);
    // Look every minute whether the payment arrived: then every channel comes back by itself.
    clearInterval(state.cutPoll);
    state.cutPoll = setInterval(function () { state.etag = ""; loadLineup(true); }, 60000);
  }

  function leaveCutChannel(toPay) {
    if (!state.cutWatching) return;
    state.cutWatching = false;
    clearInterval(state.cutPoll);
    $("cut-ribbon").hidden = true;
    if (toPay) showAccount();
  }

  $("pay-operator").addEventListener("click", watchCutChannel);

  $("pay-check").addEventListener("click", function () {
    if (state.payAccount) { openSettings("Mi cuenta"); return; }
    show("");
    if (state.payReminder) return;
    state.etag = "";
    loadLineup(true);
  });

  function today() {
    var d = new Date();
    return d.getFullYear() + "-" + (d.getMonth() + 1) + "-" + d.getDate();
  }

  // remindLater shows the reminder once a day, a little after the picture comes.
  function remindLater() {
    if (!state.account || state.account.screen !== "recordatorio" || localStorage.getItem(KEY_REMIND) === today()) return;
    setTimeout(function () {
      if (state.view !== "" || !$("remind").hidden) return;
      statement().then(function (a) {
        state.statement = a;
        var due = dueOf(a);
        $("remind-title").textContent = due ? (due.past ? "Su pago venció el " : "Su pago vence el ") + due.text : "Tiene un pago pendiente";
        $("remind-sub").textContent = "Sus canales siguen activos." + (a.balance ? " Saldo pendiente: " + money(a) : "");
        $("remind").hidden = false;
        $("remind-ok").focus();
      }).catch(function () {});
    }, 4000);
  }
  function closeRemind() {
    $("remind").hidden = true;
    localStorage.setItem(KEY_REMIND, today());
  }
  $("remind-ok").addEventListener("click", function () {
    closeRemind();
    showPay(state.statement || {}, true);
  });
  $("remind-close").addEventListener("click", closeRemind);

  // ---- the operator's messages (plan §4.11) ----
  // One at a time, only over a channel that plays: never while it loads or the banner of a change is up, never over
  // a list or a screen, never in kids mode unless the message is for kids, and always closed with OK or Back. Each
  // shows at most maxPerDay times a day on this TV; a live event the family asked for comes back when it begins.

  var msgs = { list: [], on: null, timer: 0, booted: false, pics: {}, loaded: false };
  // A message sent now reaches every TV switched on within seconds: each one waits up to this long, at random, before
  // fetching its picture, so the pictures of hundreds of TVs do not all cross the network together with the channels.
  var PIC_SPREAD = 30000;
  var MSG_AGAIN = 3600; // seconds between two showings of one message

  function loadMessages() {
    if (state.xc) return Promise.resolve();
    return call("GET", "/mensajes").then(function (r) {
      if (r.status === 200 && r.data && r.data.messages) {
        msgs.list = r.data.messages;
        // Fetch the pictures ahead, so a message never opens with an empty frame (the address is cached for good). At
        // switch-on at once; a message that arrives later waits for its picture, fetched after a random pause.
        var first = !msgs.loaded;
        msgs.loaded = true;
        msgs.list.forEach(function (m) {
          if (!m.image || m.kind === "banner" || msgs.pics[m.image]) return;
          var url = m.image;
          msgs.pics[url] = "wait";
          setTimeout(function () {
            var img = new Image();
            img.onload = img.onerror = function () {
              msgs.pics[url] = "ok";
              if (!first) messageNow();
            };
            img.src = url;
          }, first ? 0 : Math.random() * PIC_SPREAD);
        });
      }
    }).catch(function () {});
  }

  function msgSeen() {
    try {
      var s = JSON.parse(localStorage.getItem(KEY_MSG_SEEN) || "{}");
      if (s.day === today() && s.n) { s.t = s.t || {}; return s; }
    } catch (e) {}
    return { day: today(), n: {}, t: {} };
  }

  function msgOnce() {
    try { return JSON.parse(localStorage.getItem(KEY_MSG_ONCE) || "[]"); } catch (e) { return []; }
  }

  function msgReminders() {
    try { return JSON.parse(localStorage.getItem(KEY_MSG_REMIND) || "[]"); } catch (e) { return []; }
  }

  function msgCount(m, what) {
    if (m.local) return; // a reminder of the guide: the operator has nothing to count
    call("POST", "/mensajes/" + m.id + "/" + what).catch(function () {});
  }

  function msgChannel(m) {
    for (var i = 0; i < state.channels.length; i++) if (state.channels[i].key === m.channel) return i;
    return -1;
  }

  function hhmm(unix) {
    var d = new Date(unix * 1000);
    return d.getHours() + ":" + String(d.getMinutes()).padStart(2, "0");
  }

  // quietNow tells whether a message may come up: a channel playing, nothing else on the screen.
  function quietNow() {
    return !locked() && state.view === "" && !state.loading && state.current >= 0 && $("banner").hidden && $("list").hidden &&
      $("remind").hidden && $("dial").hidden && !msgs.on && Date.now() - (state.lastKey || 0) > 4000;
  }

  /** Whether a message can open: no picture, or its picture is already on this TV. */
  function picReady(m) {
    return !m.image || m.kind === "banner" || msgs.pics[m.image] === "ok";
  }

  // nextMessage picks the message to show now, if any: a reminded event that began first, then the switch-on notice
  // (only once, after booting), then the rest in the operator's order.
  function nextMessage() {
    var seen = msgSeen(), now = Date.now() / 1000, reminded = msgReminders();
    var kids = kidsMode(), pick = null;
    // A programme of the guide the family asked for, that began up to ten minutes ago.
    guideReminders().forEach(function (r) {
      if (pick || kids || now < r.start - 30) return;
      var m = { id: "guia:" + r.key + ":" + r.start, local: r, kind: "evento", channel: r.key, title: r.title, eventAt: r.start };
      if (msgChannel(m) >= 0) pick = { m: m, begun: true, reminded: true };
    });
    if (pick) return pick;
    msgs.list.forEach(function (m) {
      if (pick || (kids && !m.kids)) return;
      var times = seen.n[m.id] || 0;
      var begun = m.kind === "evento" && now >= m.eventAt && now < m.eventAt + 3600;
      if (begun && reminded.indexOf(m.id) >= 0 && times < 99) pick = { m: m, begun: true, reminded: true };
    });
    if (pick) return pick;
    // A single-time message comes first: sent now for the TVs that are on, or waiting for this one to start.
    var done = msgOnce();
    msgs.list.forEach(function (m) {
      if (pick || !m.once || (kids && !m.kids) || done.indexOf(m.id) >= 0 || !picReady(m)) return;
      if (m.kind === "evento" && m.channel && msgChannel(m) < 0) return;
      pick = { m: m, begun: m.kind === "evento" && now >= m.eventAt };
    });
    if (pick) return pick;
    // The rest: the one shown fewest times today first (the operator's order breaks ties), and a message that already
    // came up waits an hour before it comes again, so three a day are spread over the day, not one after the other.
    var fewest = -1;
    msgs.list.forEach(function (m) {
      var times = seen.n[m.id] || 0;
      if (m.once || (kids && !m.kids) || times >= m.maxPerDay) return;
      if (times > 0 && now - (seen.t[m.id] || 0) < MSG_AGAIN) return;
      if (m.kind === "anuncio" && msgs.booted) return;
      if (m.kind !== "anuncio" && !picReady(m)) return; // the announcement at switch-on does not wait
      if (m.kind === "evento" && m.channel && msgChannel(m) < 0) return;
      if (fewest >= 0 && times >= fewest) return;
      fewest = times;
      pick = { m: m, begun: m.kind === "evento" && now >= m.eventAt };
    });
    return pick;
  }

  function showMessage(p) {
    var m = p.m, el = $("msg");
    msgs.on = p;
    if (m.local) { // told once: the reminder is done
      var rest = guideReminders().filter(function (r) { return !(r.key === m.local.key && r.start === m.local.start); });
      localStorage.setItem(KEY_GUIDE_REMIND, JSON.stringify(rest));
    }
    var seen = msgSeen();
    seen.n[m.id] = p.reminded ? 99 : (seen.n[m.id] || 0) + 1;
    seen.t[m.id] = Math.floor(Date.now() / 1000);
    localStorage.setItem(KEY_MSG_SEEN, JSON.stringify(seen));
    if (m.once) localStorage.setItem(KEY_MSG_ONCE, JSON.stringify(msgOnce().concat([m.id]).slice(-200)));
    msgCount(m, "visto");
    var size = m.kind === "banner" ? "line" : m.kind === "anuncio" ? "full" : "card";
    el.className = "msg " + size + (m.kind === "evento" ? " live" : "") + placeOf(m);
    $("msg-icon").textContent = { evento: "●", banner: "i", recordatorio: "!", anuncio: "★" }[m.kind] || "i";
    var ch = m.kind === "evento" ? state.channels[msgChannel(m)] : null;
    $("msg-kicker").textContent = m.local ? "Empieza ahora · su aviso" : m.kind !== "evento" ? "" : p.begun ? "Empieza ahora · en vivo" : "Hoy " + hhmm(m.eventAt) + " · en vivo";
    $("msg-title").textContent = m.title;
    $("msg-text").textContent = (m.text || "") + (ch ? (m.text ? " · " : "") + ch.name : "");
    var ok = m.kind === "evento" ? (p.begun ? "OK · Ver ahora" : "OK · Recordarme") : m.kind === "banner" ? "" : "OK · Entendido";
    $("msg-ok").textContent = ok;
    $("msg-ok").hidden = !ok;
    // The picture, on cards and full screen; the banner is a line of text. If it does not load, the message shows without.
    var img = $("msg-img");
    img.hidden = !m.image || size === "line";
    img.onerror = function () { img.hidden = true; };
    if (!img.hidden) img.src = m.image;
    else img.removeAttribute("src");
    el.hidden = false;
    // The remote starts on OK; left and right move between OK and Atrás, and OK presses the one in focus.
    if (m.kind !== "banner") (ok ? $("msg-ok") : $("msg-close")).focus();
    clearTimeout(msgs.timer);
    if (m.kind === "banner") msgs.timer = setTimeout(function () { closeMessage(false); }, (m.seconds || 10) * 1000);
  }
  // placeOf gives the classes of where the operator put a banner or a reminder: a row (top, middle, bottom) and a
  // column (left, middle, right); none for the kind's own place.
  function placeOf(m) {
    var pos = (m.kind === "banner" || m.kind === "recordatorio") && m.position;
    if (!pos) return "";
    var v = pos.indexOf("arriba") === 0 ? "v-top" : pos.indexOf("abajo") === 0 ? "v-bot" : "v-mid";
    var h = /izquierda$/.test(pos) ? "h-left" : /derecha$/.test(pos) ? "h-right" : "h-mid";
    return " placed " + v + " " + h;
  }

  // closeMessage hides the message; closed by a key it counts as closed.
  function closeMessage(byKey) {
    if (!msgs.on) return;
    if (byKey) msgCount(msgs.on.m, "cerrado");
    clearTimeout(msgs.timer);
    $("msg").hidden = true;
    if ($("msg").contains(document.activeElement)) document.activeElement.blur();
    msgs.on = null;
  }

  function messageOK() {
    var p = msgs.on;
    if (!p) return;
    var m = p.m;
    if (m.kind === "evento" && p.begun) {
      msgCount(m, "ver");
      closeMessage(false);
      var i = msgChannel(m);
      if (i >= 0) tune(i);
      return;
    }
    if (m.kind === "evento") {
      var r = msgReminders();
      if (r.indexOf(m.id) < 0) r.push(m.id);
      localStorage.setItem(KEY_MSG_REMIND, JSON.stringify(r.slice(-20)));
      msgCount(m, "cerrado");
      $("msg-kicker").textContent = "Listo: le avisamos a las " + hhmm(m.eventAt);
      $("msg-ok").hidden = true;
      clearTimeout(msgs.timer);
      msgs.timer = setTimeout(function () { closeMessage(false); }, 2500);
      return;
    }
    closeMessage(true);
  }
  $("msg-ok").addEventListener("click", messageOK);
  $("msg-close").addEventListener("click", function () { closeMessage(true); });

  // Every 20 s, a message that is due comes up if the screen is quiet; the list is asked again every 5 minutes, and
  // at once when the live events say it changed.
  function messageNow() {
    if (!quietNow()) return;
    var p = nextMessage();
    if (p) showMessage(p);
    msgs.booted = true;
  }
  setInterval(messageNow, 20000);

  // A newer app on the server: reload once nobody has touched the remote for two minutes and nothing is open on the
  // screen (the channel comes back by itself, as at switch-on), or at once if the screen is on an error.
  setInterval(function () {
    if (!state.newBuild) return;
    var idle = Date.now() - (state.lastKey || 0) > 120000;
    if ((idle && quietNow()) || (idle && state.view === "notice")) location.reload();
  }, 15000);
  setInterval(loadMessages, 5 * 60 * 1000);

  // ---- live events ----

  // The lineup names a stream (Server-Sent Events) where Nodo says, within seconds, that something of this TV
  // changed: "mensajes" brings the messages again and shows one that is due; "estado" reads the lineup, which
  // brings the config and the account with it (kids mode, a payment reminder). The polls stay as they were, so a
  // TV whose stream breaks (a proxy, a network that cuts long connections) only hears it a little later.
  var live = { src: null, url: "", wait: 0 };
  function listen(url) {
    if (!window.EventSource || !url || url === live.url) return;
    if (live.src) live.src.close();
    live.url = url;
    var src = new EventSource(url);
    live.src = src;
    src.addEventListener("mensajes", function () {
      loadMessages().then(function () { setTimeout(messageNow, 1500); });
    });
    src.addEventListener("estado", function () { loadLineup(false); });
    src.onerror = function () {
      // Closed for good (an expired ticket answers 401): the next lineup brings a fresh address.
      if (src.readyState !== 2) return;
      live.url = "";
      clearTimeout(live.wait);
      live.wait = setTimeout(function () { loadLineup(false); }, 15000);
    };
  }

