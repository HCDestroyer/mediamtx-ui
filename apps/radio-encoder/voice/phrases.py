"""What the voice says: "Son las diez de la mañana" + "con treinta minutos". 24 hours and 60 minutes make every time."""
import subprocess

import numpy as np

UNITS = ["", "un", "dos", "tres", "cuatro", "cinco", "seis", "siete", "ocho", "nueve", "diez", "once", "doce", "trece",
         "catorce", "quince", "dieciséis", "diecisiete", "dieciocho", "diecinueve", "veinte", "veintiún", "veintidós",
         "veintitrés", "veinticuatro", "veinticinco", "veintiséis", "veintisiete", "veintiocho", "veintinueve"]
TENS = {3: "treinta", 4: "cuarenta", 5: "cincuenta"}


def number(n):
    if n < 30:
        return UNITS[n]
    return TENS[n // 10] + (" y " + UNITS[n % 10] if n % 10 else "")


def hour(h):
    part = "de la madrugada" if 1 <= h <= 5 else "de la mañana" if 6 <= h <= 11 else "del mediodía" if h == 12 else \
        "de la tarde" if 13 <= h <= 18 else "de la noche"
    n = h % 12 or 12
    return ("Es la una " if n == 1 else "Son las " + number(n) + " ") + part


def minute(m):
    return "en punto" if m == 0 else "con un minuto" if m == 1 else "con " + number(m) + " minutos"


def read(path, rate):
    """The sound of a file, in one channel."""
    out = subprocess.run(["ffmpeg", "-v", "error", "-i", path, "-f", "f32le", "-ar", str(rate), "-ac", "1", "-"],
                         capture_output=True, check=True).stdout
    return np.frombuffer(out, np.float32)
