#!/usr/bin/env python3
"""Nodo Radio for Android on an emulator that is already running: the way out of the remote control and of the phone's own
booth, and two booths of one station kept apart. It starts a throwaway Radio server and a throwaway booth with its
remote control, and drives the app by adb. Python's own library is enough.

  python3 apps/radio-android/e2e/leaving.py APK RADIO_BIN BOOTH_BIN [SHOTS_DIR]

RADIO_BIN: go build ./cmd/nodo-radio (agent/). BOOTH_BIN: go build . (apps/radio-encoder/). Both for this machine.
"""
import json, os, re, subprocess, sys, tempfile, time, urllib.error, urllib.parse, urllib.request
import xml.etree.ElementTree as ET

APK, RADIO, BOOTH = sys.argv[1:4]
SHOTS = sys.argv[4] if len(sys.argv) > 4 else ""
PANEL, AIR, PAGE = 19990, 18300, 18295
HOST = "10.0.2.2"  # this machine, as the emulator sees it
PASSWORD = "correct horse battery"  # test value for throwaway servers
PKG = os.environ.get("PKG", "com.nodo.radio.debug")  # the debug build; the release is com.nodo.radio
PART = os.environ.get("PART", "")  # "phone" (its own booth) or "remote" (the remote control) for only that half
log = []


def check(name, ok, extra=""):
    log.append(ok)
    print(("PASS " if ok else "FAIL ") + name, extra, flush=True)


def adb(*a, **k):
    return subprocess.run(["adb", *a], capture_output=True, text=True, timeout=k.get("timeout", 40)).stdout


def nodes():
    """What is on the screen; a screen that never rests gives nothing, and it is asked again."""
    for _ in range(4):
        out = adb("exec-out", "uiautomator", "dump", "/dev/tty")
        i = out.find("<?xml")
        if i >= 0:
            root = ET.fromstring(out[i:out.rfind(">") + 1])
            return [n.attrib for n in root.iter("node")]
    return []


def said(n):
    return (n.get("text") or n.get("content-desc") or "").strip()


def find(text, exact=True):
    for n in nodes():
        t = said(n)
        if t == text or (not exact and text.lower() in t.lower()):
            return n
    return None


def until(what, cond, seconds=25):
    end = time.time() + seconds
    while time.time() < end:
        r = cond()
        if r:
            return r
        time.sleep(0.3)
    shot("timeout")
    raise SystemExit(f"timed out: {what}; on screen: {[said(n) for n in nodes() if said(n)][:25]}")


def tap(text, exact=True):
    n = until(f"«{text}»", lambda: find(text, exact))
    x1, y1, x2, y2 = map(int, re.findall(r"\d+", n["bounds"]))
    adb("shell", "input", "tap", str((x1 + x2) // 2), str((y1 + y2) // 2))
    time.sleep(0.4)


def back():
    adb("shell", "input", "keyevent", "KEYCODE_BACK")
    time.sleep(0.5)


def shot(name):
    if SHOTS:
        with open(os.path.join(SHOTS, f"app-{name}.png"), "wb") as f:
            f.write(subprocess.run(["adb", "exec-out", "screencap", "-p"], capture_output=True, timeout=30).stdout)


def link(url):
    adb("shell", f"am start -W -n {PKG}/com.nodo.radio.ui.MainActivity -a android.intent.action.VIEW -d '{url}'")
    time.sleep(1)


def call(url, method="GET", body=None, headers=None):
    q = urllib.request.Request(url, method=method, data=None if body is None else json.dumps(body).encode(),
                               headers={"Content-Type": "application/json", **(headers or {})})
    with urllib.request.urlopen(q, timeout=10) as r:
        return r.headers, json.loads(r.read() or b"null")


def answers(url):
    try:
        urllib.request.urlopen(url, timeout=2)
        return True
    except urllib.error.HTTPError:
        return True
    except OSError:
        return False


def main(tmp, started):
    data = os.path.join(tmp, "radio")
    os.mkdir(data)
    started.append(subprocess.Popen([RADIO, "-listen", f"127.0.0.1:{PANEL}", "-data", data], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL))
    until("the server", lambda: answers(f"http://127.0.0.1:{PANEL}/") and os.path.exists(os.path.join(data, "token")))
    auth = {"Authorization": "Bearer " + open(os.path.join(data, "token")).read().strip()}
    api = f"http://127.0.0.1:{PANEL}/api/v1/radio/"
    _, s = call(api + "settings", headers=auth)
    call(api + "settings", "PUT", {"port": AIR, "shoutcastPort": -1, "burstMs": s["burstMs"], "metaInt": s["metaInt"], "maxListeners": 0, "srtPort": 0}, auth)
    booths = [("main", "Estudio", "studioPass123", 0), ("cabina2", "Movil", "mobilePass123", 10)]
    call(api + "stations", "POST", {"id": "prueba", "name": "Radio Prueba", "inputs": [dict(zip(("id", "name", "password", "priority"), b)) for b in booths]}, auth)

    settings = os.path.join(tmp, "cabina.json")
    subprocess.run([BOOTH, "password", "-settings", settings], input=PASSWORD + "\n", text=True, capture_output=True, check=True)
    started.append(subprocess.Popen([BOOTH, "serve", "-listen", f"127.0.0.1:{PAGE}", "-settings", settings, "-remote"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL))
    page = f"http://127.0.0.1:{PAGE}/"
    until("the booth", lambda: answers(page))
    heads, _ = call(page + "api/login", "POST", {"password": PASSWORD})
    cookie = {"Cookie": heads["Set-Cookie"].split(";")[0]}
    call(page + "api/remote", "PUT", {"on": True}, cookie)
    _, remote = call(page + "api/remote/pair", "POST", {}, cookie)
    invite = re.sub(r"(?<=[?&]a=)[^&]*", HOST, remote["pair"]["link"])
    invite = re.sub(r"(?<=[?&]n=)[^&]*", "PC-Prueba", invite)

    adb("uninstall", PKG)
    print(adb("install", "-r", "-g", APK, timeout=120).strip())

    if PART != "remote":
        phone_booth(api, auth, booths)
    if PART != "phone":
        remote_control(invite, started[1])


def phone_booth(api, auth, booths):
    # Two booths of one station, by their codes.
    for i, n, k, _ in booths:
        q = urllib.parse.urlencode({"v": 1, "u": f"http://{HOST}:{AIR}", "m": "prueba", "k": k, "n": "Radio Prueba", "i": i, "b": n})
        link("nodocabina://emisora?" + q)
        shot(f"add-{i}")
        tap("Agregar")
        until("the phone's booth", lambda: find("Salir al aire"))
        shot(f"cabin-{i}")
        adb("shell", "input", "tap", "1", "1")
        back()
        until("the list", lambda: find("Transmitir desde este celular"))
    kept = sum(1 for n in nodes() if said(n).startswith("Radio Prueba"))
    shot("home")
    check("two booths of one station are kept apart", kept == 2, f"{kept} on the list")
    check("Back leaves the phone's booth", True)
    tap("Radio Prueba", False)
    until("the phone's booth", lambda: find("Salir al aire"))
    out = find("Volver")
    check("the phone's booth has a way out that is seen", out is not None)
    if out is not None:
        tap("Volver")
        until("the list", lambda: find("Transmitir desde este celular"))
        check("and it leads to the list", True)

    # The same on the air: it asks, and the three answers do what they say.
    if out is not None:
        tap("Radio Prueba", False)
        tap("Salir al aire")
        until("the question", lambda: find("¿Salir al aire?"))
        dialog = [n for n in nodes() if said(n) == "Salir al aire"]
        x1, y1, x2, y2 = map(int, re.findall(r"\d+", dialog[-1]["bounds"]))
        adb("shell", "input", "tap", str((x1 + x2) // 2), str((y1 + y2) // 2))
        on = lambda: call(api + "stations", headers=auth)[1][0]["live"]["onAir"]
        until("the phone on the air", on)
        back()
        until("the question", lambda: find("Cortar y volver"))
        shot("leave-on-air")
        tap("Quedarme aquí")
        check("on the air, staying keeps the booth", find("Cortar") is not None and on())
        tap("Volver")
        tap("Volver sin cortar")
        until("the list", lambda: find("Transmitir desde este celular"))
        time.sleep(2)
        check("it can be left without cutting", on())
        shot("home-on-air")
        shown = [said(n) for n in nodes()]
        check("the list says which one is on the air", any(x.startswith("En el aire · Cabina: ") for x in shown), str(shown[:14]))
        tap("Radio Prueba", False)
        back()
        tap("Cortar y volver")
        until("the list", lambda: find("Transmitir desde este celular"))
        until("the station off the air", lambda: not on())
        check("and cut on the way out", True)


def remote_control(invite, booth):
    link(invite)
    tap("Vincular")
    until("the booth's page", lambda: find("Salir al aire", False) or find("SALIR AL AIRE", False), 60)
    time.sleep(1)
    shot("remote")
    out = find("Volver")
    check("the remote control has a way out that is seen", out is not None)
    if out is not None:
        tap("Volver")
        until("the list", lambda: find("Manejar una cabina"))
        check("and it leads to the list", True)
        tap("En una computadora", False)  # the booth says its own name once paired
        until("the booth's page", lambda: find("Salir al aire", False) or find("SALIR AL AIRE", False), 60)
    # Back, with a page that no longer answers: the way out does not depend on it.
    booth.send_signal(19)  # SIGSTOP: the booth hangs, as a computer that went to sleep
    time.sleep(1)
    for _ in range(3):
        back()
        if find("Manejar una cabina"):
            break
    check("Back leaves the remote control too, with the booth hung", find("Manejar una cabina") is not None)
    shot("after-back")
    booth.send_signal(18)


with tempfile.TemporaryDirectory() as tmp:
    started = []
    try:
        main(tmp, started)
    finally:
        for p in started:
            p.send_signal(18)
            p.kill()
sys.exit(0 if all(log) else 1)
