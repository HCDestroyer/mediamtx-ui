// Nodo TV: the light web app of Nodo (browser, LG webOS and Samsung Tizen). It speaks the device API (/nodo/v1,
// described in /nodo/v1/openapi.yaml) and plays HLS: natively where the browser can (Safari, the TVs), with hls.js
// elsewhere. Plain ES2015 with promises, no build step, so older TV browsers run it as it is. The screens follow the
// design in .claude/plan/diseno-tv.
(function () {
  "use strict";

  // ---- Older TV browsers (LG webOS 5 and older Tizen run Chrome 68 or less) ----
  // They lack :focus-visible (no ring would show where the remote is) and the gap of flex boxes (every row of the
  // design would touch). The first gets a plain :focus ring; the second is drawn with margins on the children of
  // each flex box that asks for a gap, kept in step as the screens change. Newer browsers skip all of it.
  (function oldBrowsers() {
    var root = document.documentElement;
    try { document.querySelector(":focus-visible"); } catch (e) { root.className += " old-focus"; }
    var probe = document.createElement("div");
    probe.style.cssText = "display:flex;flex-direction:column;gap:1px;position:absolute;visibility:hidden";
    probe.appendChild(document.createElement("div"));
    probe.appendChild(document.createElement("div"));
    root.appendChild(probe);
    var flexGap = probe.scrollHeight === 1;
    root.removeChild(probe);
    if (flexGap) return;
    root.className += " old-gap";
    var px = function (v) { var n = parseFloat(v); return isNaN(n) ? 0 : n; };
    function lay(box) {
      var cs = getComputedStyle(box);
      if (cs.display !== "flex" && cs.display !== "inline-flex") return;
      var col = px(cs.columnGap), row = px(cs.rowGap);
      var dir = cs.flexDirection, wrap = cs.flexWrap !== "nowrap";
      var vertical = dir.indexOf("column") === 0, reverse = dir.indexOf("reverse") > 0;
      if (!col && !row && !vertical) return;
      // The items: shown elements and bare text (an icon then its words). Text takes no margin, so the gap between
      // two items goes after the first when it is an element, else before the second.
      var items = [];
      for (var n = box.firstChild; n; n = n.nextSibling) {
        if (n.nodeType === 3) { if (/\S/.test(n.nodeValue)) items.push(n); continue; }
        if (n.nodeType !== 1) continue;
        var ns = n.style;
        ns.marginLeft = ns.marginRight = ns.marginTop = ns.marginBottom = "";
        if (n.hidden) continue;
        var ncs = getComputedStyle(n);
        if (ncs.display === "none" || ncs.position === "absolute" || ncs.position === "fixed") continue;
        items.push(n);
      }
      // Chrome 68 lets the items of a column shrink below their content, so they ride over each other; newer browsers
      // keep each at least as tall as what it holds (min-height: auto). Do the same, except for the parts that scroll
      // or set a minimum of their own.
      if (vertical) for (var v = 0; v < items.length; v++) {
        var vi = items[v];
        if (vi.nodeType !== 1) continue;
        var vcs = getComputedStyle(vi);
        if (vcs.minHeight === "auto" && vcs.overflowY === "visible" && vcs.flexShrink !== "0") vi.style.flexShrink = "0";
      }
      var start = vertical ? (reverse ? "marginBottom" : "marginTop") : (reverse ? "marginRight" : "marginLeft");
      var end = vertical ? (reverse ? "marginTop" : "marginBottom") : (reverse ? "marginLeft" : "marginRight");
      var gap = (vertical ? row : col) + "px";
      // Margins only for a gap there is: a zero would cover the margins the style sheet gives.
      if (wrap ? !col && !row : !(vertical ? row : col)) return;
      for (var i = 0; i < items.length; i++) {
        var it = items[i];
        if (wrap) {
          if (it.nodeType === 1) {
            if (col && !vertical) it.style.marginLeft = col + "px";
            if (row && (i || !vertical)) it.style.marginTop = row + "px";
          }
          continue;
        }
        if (i === items.length - 1) break;
        if (it.nodeType === 1) it.style[end] = gap;
        else if (items[i + 1].nodeType === 1) items[i + 1].style[start] = gap;
      }
      if (wrap && !vertical) { if (col) box.style.marginLeft = -col + "px"; if (row) box.style.marginTop = -row + "px"; }
    }
    // A box whose children changed is laid again with what came in; a class or hidden flip only touches the element
    // and its box, so a key press in a long list costs a couple of elements, not the list.
    var shallow = [], deep = [];
    function flush() {
      var s = shallow, d = deep;
      shallow = []; deep = [];
      for (var i = 0; i < d.length; i++) {
        lay(d[i]);
        var all = d[i].querySelectorAll("*");
        for (var j = 0; j < all.length; j++) lay(all[j]);
      }
      for (var k = 0; k < s.length; k++) lay(s[k]);
    }
    function queue(list, el) {
      if (!el || el.nodeType !== 1 || list.indexOf(el) >= 0) return;
      list.push(el);
    }
    function start() {
      queue(deep, document.body);
      flush();
      new MutationObserver(function (records) {
        for (var i = 0; i < records.length; i++) {
          var r = records[i];
          if (r.type === "childList") {
            queue(shallow, r.target);
            for (var n = 0; n < r.addedNodes.length; n++) queue(deep, r.addedNodes[n]);
          } else {
            queue(shallow, r.target);
            queue(shallow, r.target.parentNode);
          }
        }
        // Laid out here, before the browser paints: a list drawn again (Opciones on each change, the steps of the
        // network test) never shows a frame without its gaps, which made the rest jump. Margins are styles, which
        // this observer does not watch, so laying out never calls it again.
        flush();
      }).observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ["hidden", "class"] });
    }
    if (document.body) start(); else document.addEventListener("DOMContentLoaded", start);
  })();

