import { describe, expect, it } from "vitest";
import { clientMessage, monthsUntil, moveLine, newPassword, resellerLinesCsv, termPrice, type ResellerLine } from "./resellers";

describe("resellerLinesCsv", () => {
  const labels = {
    header: ["Usuario", "Nombre", "Contacto", "Paquete", "Vence", "Estado", "Prueba", "Nota", "Última conexión"],
    states: { activo: "Activa", corte: "Pausada" },
    pkgName: (id?: number) => (id === 2 ? "Básico" : ""),
    yes: "Sí",
  };
  const at = (y: number, m: number, d: number) => new Date(y, m - 1, d, 12).getTime() / 1000;

  it("writes one row per line with a header, for Excel", () => {
    const lines: ResellerLine[] = [
      { id: 1, username: "ana", name: "Ana, de la tienda", contact: "5555", state: "activo", packageId: 2, expiresAt: at(2027, 1, 5), created: 0, trial: true },
      { id: 2, username: "beto", state: "corte", created: 0, lastSeen: at(2026, 12, 18) },
    ];
    const csv = resellerLinesCsv(lines, labels);
    expect(csv.startsWith("﻿")).toBe(true);
    const rows = csv.slice(1).trimEnd().split("\r\n");
    expect(rows[0]).toBe(labels.header.join(","));
    expect(rows[1]).toBe('ana,"Ana, de la tienda",5555,Básico,2027-01-05,Activa,Sí,,');
    expect(rows[2]).toBe("beto,,,,,Pausada,,,2026-12-18");
  });

  it("keeps a formula as text", () => {
    const csv = resellerLinesCsv([{ id: 1, username: "x", name: "=HYPERLINK(\"evil\")", state: "activo", created: 0 }], labels);
    expect(csv).toContain(`"'=HYPERLINK(""evil"")"`);
  });
});

describe("clientMessage", () => {
  const t = {
    title: "¡Lista!", server: "Servidor: {value}", username: "Usuario: {value}", password: "Contraseña: {value}",
    passwordKept: "Contraseña: la que te di", expires: "Vence: {value}", never: "Vence: no vence", app: "App: Nodo Play",
  };

  it("has everything the client needs right after the sale", () => {
    expect(clientMessage({ server: "http://tv.example", username: "ana", password: "secreta1", expires: "5 ene 2027" }, t))
      .toBe("¡Lista!\nServidor: http://tv.example\nUsuario: ana\nContraseña: secreta1\nVence: 5 ene 2027\nApp: Nodo Play");
  });

  it("later, without the password or an expiry", () => {
    expect(clientMessage({ server: "http://tv.example", username: "ana" }, t))
      .toBe("¡Lista!\nServidor: http://tv.example\nUsuario: ana\nContraseña: la que te di\nApp: Nodo Play");
  });
});

describe("sale terms", () => {
  const now = Math.floor(new Date(2027, 0, 10, 12).getTime() / 1000);
  const p = { credits: 2, forever: 30 };
  const at = (y: number, m: number, d: number) => Math.floor(new Date(y, m, d, 23, 59, 59).getTime() / 1000);

  it("charges whole months, every month begun up to a date, or once for good", () => {
    expect(termPrice(p, { months: 24 }, now)).toMatchObject({ cost: 48, months: 24 });
    expect(termPrice(p, { until: at(2027, 2, 15) }, now)).toEqual({ cost: 6, ends: at(2027, 2, 15), months: 3 });
    expect(termPrice(p, { forever: true }, now)).toEqual({ cost: 30, ends: 0, months: 0 });
    expect(monthsUntil(now, at(2027, 0, 20))).toBe(1);
  });

  it("refuses what the agent would refuse", () => {
    expect(termPrice({ credits: 2 }, { forever: true }, now)).toBeNull();
    expect(termPrice(p, { months: 37 }, now)).toBeNull();
    expect(termPrice(p, { months: 0 }, now)).toBeNull();
    expect(termPrice(p, { until: now - 60 }, now)).toBeNull();
    expect(termPrice(p, { until: at(2030, 5, 1) }, now)).toBeNull();
  });

  it("a renewal counts from the current end while it lasts", () => {
    const ends = at(2027, 1, 10);
    expect(termPrice(p, { until: at(2027, 1, 20) }, now, ends)).toMatchObject({ months: 1, cost: 2 });
  });

  it("a dearer package also charges the difference for the time left, as the agent does", () => {
    const ends = at(2029, 0, 1); // about three years left
    const months = monthsUntil(now, ends);
    expect(termPrice({ credits: 10, was: 1 }, { months: 1 }, now, ends)?.cost).toBe(10 + 9 * months);
    expect(termPrice({ credits: 1, was: 10 }, { months: 1 }, now, ends)?.cost).toBe(1);
    expect(termPrice({ credits: 10, was: 1 }, { months: 1 }, now, now - 60)?.cost).toBe(10);
    expect(termPrice({ credits: 10, forever: 40, was: 1 }, { forever: true }, now, ends)?.cost).toBe(40);
  });

  it("history lines and passwords", () => {
    expect(moveLine("ana · 1 mes(es)")).toBe("ana · 1 mes");
    expect(moveLine("ana · 3 mes(es)")).toBe("ana · 3 meses");
    const pw = newPassword((n) => new Uint8Array(n).map((_, i) => i * 7));
    expect(pw).toHaveLength(12);
    expect(pw).not.toMatch(/[0O1lI]/);
  });
});
