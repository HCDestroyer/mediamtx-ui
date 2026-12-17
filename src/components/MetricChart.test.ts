import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { MetricChart } from "./MetricChart";
import { NodeMetricsRow } from "./NodeMetricsCard";
import type { NodeMetrics } from "../core/agent/types";

const base = { title: "CPU", range: [0, 30] as const, format: (v: number) => `${Math.round(v)}%`, empty: "Sin datos", startLabel: "hace 60 min", endLabel: "ahora" };

describe("MetricChart", () => {
  it("draws one path per series, the axis top and the last values", () => {
    const html = renderToStaticMarkup(
      createElement(MetricChart, {
        ...base,
        times: [0, 15, 30],
        series: [
          { label: "Bajada", color: "var(--accent)", values: [10, 20, 30] },
          { label: "Subida", color: "var(--success)", values: [5, undefined, 7] },
        ],
      }),
    );
    expect(html.match(/<path /g)?.length).toBe(2);
    expect(html).toContain('d="M0.0,64.0L150.0,48.0L300.0,32.0"'); // top rounds 30 up to 50
    expect(html).toContain('d="M0.0,72.0l0.1,0M300.0,68.8l0.1,0"'); // lone points are dots
    expect(html).toContain("50%"); // axis top
    expect(html).toContain('aria-label="CPU: Bajada 30%, Subida 7%"');
    expect(html).toContain("hace 60 min");
  });

  it("uses a fixed top for percentages", () => {
    const html = renderToStaticMarkup(createElement(MetricChart, { ...base, times: [0, 30], yMax: 100, series: [{ label: "CPU", color: "red", values: [50, 50] }] }));
    expect(html).toContain('d="M0.0,40.0L300.0,40.0"');
    expect(html).toContain("100%");
  });

  it("shows the empty text when no series has a value", () => {
    const html = renderToStaticMarkup(createElement(MetricChart, { ...base, times: [0, 15], series: [{ label: "CPU", color: "red", values: [undefined, undefined] }] }));
    expect(html).toContain("Sin datos");
    expect(html).not.toContain("<svg");
  });
});

describe("NodeMetricsRow", () => {
  const props = { range: [0, 3600] as [number, number], intervalSec: 15, windowSec: 3600, nowSec: 3600 };

  it("shows a reporting node with its version and memory", () => {
    const node: NodeMetrics = {
      id: "sc-pacu", name: "SC-PACU", kind: "nodo", reporting: true, lastAt: 3600,
      last: { cpu: 30, memUsedKB: 2 * 1024 * 1024, memTotalKB: 8 * 1024 * 1024, rxBps: 1e8, txBps: 2e8, version: "0.5.37" },
      points: [{ t: 3585, cpu: 20, mem: 25, rxBps: 1e8, txBps: 2e8 }, { t: 3600, cpu: 30, mem: 25, rxBps: 1e8, txBps: 2e8 }],
    };
    const html = renderToStaticMarkup(createElement(NodeMetricsRow, { node, ...props }));
    expect(html).toContain("SC-PACU");
    expect(html).toContain("0.5.37");
    expect(html).toContain("2.0 de 8.0 GB");
    expect(html).toContain("interfaces físicas");
    expect(html.match(/<svg/g)?.length).toBe(3);
  });

  it("degrades for an older agent: no machine figures, the tunnel as network", () => {
    const node: NodeMetrics = { id: "sc-chm", name: "SC-CHM", kind: "nodo", reporting: false, points: [{ t: 3585, tunRxBps: 8e6, tunTxBps: 4e5 }, { t: 3600, tunRxBps: 8e6, tunTxBps: 4e5 }] };
    const html = renderToStaticMarkup(createElement(NodeMetricsRow, { node, ...props }));
    expect(html).toContain("Sin datos del equipo");
    expect(html).toContain("versión anterior del agente");
    expect(html).toContain("túnel WireGuard");
    expect(html.match(/<svg/g)?.length).toBe(1);
  });

  it("does not break with no points at all", () => {
    const node: NodeMetrics = { id: "x", name: "X", kind: "mikrotik", reporting: false, points: [] };
    const html = renderToStaticMarkup(createElement(NodeMetricsRow, { node, ...props }));
    expect(html).toContain("Esperando la primera muestra");
    expect(html).toContain("MikroTik");
  });
});
