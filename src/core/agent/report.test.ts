import { describe, expect, it } from "vitest";
import { effectOf, reportCsv, type IptvReport } from "./iptv";

const labels = {
  kinds: { cargo: "Cargo", pago: "Pago", ajuste: "Ajuste" },
  methods: { efectivo: "Efectivo", deposito: "Depósito" },
  header: ["Fecha", "Abonado", "Usuario", "Tipo", "Periodo", "Forma de pago", "Monto", "Nota", "Registró"],
};

const rep: IptvReport = {
  from: "2027-01-01", to: "2027-01-31", currency: "GTQ", charged: 15000, paid: 15000, adjusted: -500, byMethod: { efectivo: 15000 },
  billed: 1, overdue: 0, cut: 0, owed: 0,
  lines: [
    { id: 1, subscriberId: 7, username: "ana", name: "Ana, de la 5a", kind: "cargo", amount: 15000, period: "2027-01", at: new Date(2027, 0, 15, 8, 5).getTime() / 1000 },
    { id: 2, subscriberId: 7, username: "ana", kind: "pago", amount: 15000, method: "efectivo", note: 'boleta "12"', actor: "sara", at: new Date(2027, 0, 16, 9, 0).getTime() / 1000 },
    { id: 3, subscriberId: 7, username: "ana", kind: "ajuste", amount: -500, note: "=HYPERLINK(1)", actor: "sara", at: new Date(2027, 0, 16, 9, 1).getTime() / 1000 },
  ],
};

describe("the month's collections as a spreadsheet", () => {
  it("gives each line its effect on the balance", () => {
    expect(rep.lines.map(effectOf)).toEqual([15000, -15000, -500]);
  });

  it("writes one row per movement that Excel opens as is", () => {
    const csv = reportCsv(rep, labels);
    expect(csv.startsWith("﻿Fecha,Abonado,")).toBe(true);
    const rows = csv.trim().split("\r\n");
    expect(rows).toHaveLength(4);
    expect(rows[1]).toBe('2027-01-15 08:05,"Ana, de la 5a",ana,Cargo,2027-01,,150.00,,Nodo');
    expect(rows[2]).toBe('2027-01-16 09:00,ana,ana,Pago,,Efectivo,-150.00,"boleta ""12""",sara');
  });

  it("never lets a note run as a formula", () => {
    expect(reportCsv(rep, labels).split("\r\n")[3]).toContain(",'=HYPERLINK(1),");
  });
});
