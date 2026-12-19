import { describe, expect, it } from "vitest";
import { resellerLinesCsv, type ResellerLine } from "./resellers";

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
