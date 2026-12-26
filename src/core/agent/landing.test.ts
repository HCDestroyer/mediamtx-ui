import { describe, expect, it } from "vitest";
import type { Lead, Plan } from "../landing/types";
import { createAgentClient } from "./api";
import { createDemoAgentTransport, DEMO_AGENT_TOKEN, DEMO_AGENT_URL } from "./demo";
import {
  blankDownload, versionInName, withReleases,
  blankPlan, duplicatePlan, fileSize, freeId, isHexColor, landingApi, leadsCsv, money, move, same, telLink, whatsappLink,
} from "./landing";

const plan = (id: string, name = id): Plan => ({
  id, category: "TV", name, tagline: "", price: 100, period: "month", setup: 0, features: ["a"], highlighted: true, cta: "Contratar", payLink: "", active: true,
});

describe("landing helpers", () => {
  it("writes amounts the way the site does", () => {
    expect(money(2490, "Q")).toBe("Q 2,490");
    expect(money(6018.5, "Q")).toBe("Q 6,018.50");
    expect(money(0, "US$")).toBe("US$ 0");
    expect(money(-5, "")).toBe("-5");
  });

  it("builds contact links only from usable numbers", () => {
    expect(whatsappLink("+502 5521-8890")).toBe("https://wa.me/50255218890");
    expect(whatsappLink("5521 8890", "Hola")).toBe("https://wa.me/55218890?text=Hola");
    expect(whatsappLink("12")).toBe("");
    expect(telLink("+502 5521-8890")).toBe("tel:+50255218890");
    expect(telLink("abc")).toBe("");
  });

  it("moves items within the list only", () => {
    expect(move(["a", "b", "c"], 0, 1)).toEqual(["b", "a", "c"]);
    expect(move(["a", "b", "c"], 2, -1)).toEqual(["a", "c", "b"]);
    expect(move(["a", "b"], 0, -1)).toEqual(["a", "b"]);
  });

  it("gives new and copied plans their own id", () => {
    const plans = [plan("radio-pro", "Radio Pro")];
    expect(freeId("Radio Pro", plans)).toBe("radio-pro-2");
    expect(freeId("Televisión básica", [])).toBe("television-basica");
    expect(blankPlan(plans).id).toBe("plan");
    const copied = duplicatePlan(plans, 0, "(copia)");
    expect(copied.map((p) => p.id)).toEqual(["radio-pro", "radio-pro-2"]);
    expect(copied[1]).toMatchObject({ name: "Radio Pro (copia)", highlighted: false });
    expect(copied[1]?.features).not.toBe(plans[0]?.features);
  });

  it("checks colors, sizes and drafts", () => {
    expect(isHexColor("#b8ff3d")).toBe(true);
    expect(isHexColor("a3e635")).toBe(false);
    expect(fileSize(1240)).toBe("1 KB");
    expect(fileSize(2_500_000)).toBe("2,5 MB");
    expect(same({ a: [1] }, { a: [1] })).toBe(true);
    expect(same({ a: [1] }, { a: [2] })).toBe(false);
  });

  it("exports requests as CSV, quoting what needs it", () => {
    const lead: Lead = { id: "1", created: 0, name: "Ana, Pérez", company: "", email: "a@b.example", phone: "", interest: "Radios", message: 'Dijo "hola"', status: "new", note: "" };
    const csv = leadsCsv([lead], (s) => (s === "new" ? "Nueva" : s));
    expect(csv.split("\n")[0]).toBe("fecha,nombre,empresa,correo,telefono,interes,mensaje,estado,nota");
    expect(csv).toContain('"Ana, Pérez"');
    expect(csv).toContain('"Dijo ""hola"""');
    expect(csv).toContain(",Nueva,");
  });
});

describe("landing downloads", () => {
  it("read the version in an installer's name", () => {
    expect(versionInName("nodo-play-0.14.1.apk")).toBe("0.14.1");
    expect(versionInName("com.nodo.tv_0.4.1_all.ipk")).toBe("0.4.1");
    expect(versionInName("C:\\v1.2\\setup.exe")).toBe("");
  });

  it("publish and delete versions without losing the texts being written", async () => {
    const api = landingApi(createAgentClient({ baseUrl: DEMO_AGENT_URL, token: DEMO_AGENT_TOKEN, transport: createDemoAgentTransport() }));
    const list = await api.downloads();
    expect(list.map((d) => d.id)).toEqual(["play-android", "play-windows", "radio-windows", "radio-android", "enlace-windows", "enlace-linux", "estudio-windows"]);
    const up = await api.uploadRelease("radio-android", "0.3.0", new File(["PK"], "nodo-radio-0.3.0.apk"));
    expect(up.releases.map((r) => r.version)).toEqual(["0.3.0"]);
    const draft = withReleases(list.map((d) => ({ ...d, text: "escribiendo" })), up);
    expect(draft[3]).toMatchObject({ text: "escribiendo", releases: up.releases });
    // The versions never come from the list that is saved.
    const kept = await api.saveDownloads([...draft.map((d) => ({ ...d, releases: [] })), { ...blankDownload(draft), name: "Otra" }]);
    expect(kept[3]?.releases).toHaveLength(1);
    expect(kept[7]).toMatchObject({ id: "app", releases: [] });
    expect((await api.removeRelease("play-android", "0.14.1")).releases[0]?.version).toBe("0.13.2");
  });
});

describe("landing client against the demo agent", () => {
  const client = () => createAgentClient({ baseUrl: DEMO_AGENT_URL, token: DEMO_AGENT_TOKEN, transport: createDemoAgentTransport() });

  it("reads and saves the content and the plans", async () => {
    const api = landingApi(client());
    const content = await api.content();
    expect(content.brand.name).toBe("Nodo");
    await api.saveContent({ ...content, brand: { ...content.brand, name: "Mi TV" } });
    expect((await api.content()).brand.name).toBe("Mi TV");
    await api.reset("content");
    expect((await api.content()).brand.name).toBe("Nodo");
    const plans = await api.plans();
    expect(plans.length).toBeGreaterThan(0);
    await expect(api.savePlans([...plans, { ...plans[0]!, name: "otro" }])).rejects.toMatchObject({ status: 400 });
  });

  it("keeps the Telegram token write-only", async () => {
    const api = landingApi(client());
    const s = await api.settings();
    expect(s.notify.telegramSet).toBe(false);
    await expect(api.testNotify()).rejects.toMatchObject({ status: 400 });
    const saved = await api.saveSettings({ ...s, notify: { ...s.notify, telegramToken: "123:abc" } });
    expect(saved.notify).toEqual({ telegramChat: "", telegramSet: true, webhook: "" });
    await api.testNotify();
    const cleared = await api.saveSettings({ ...saved, notify: { ...saved.notify, telegramToken: "", clearTelegram: true } });
    expect(cleared.notify.telegramSet).toBe(false);
  });

  it("changes orders and counts what needs a look", async () => {
    const api = landingApi(client());
    const before = await api.summary();
    const review = (await api.orders()).find((o) => o.status === "review")!;
    const receipt = await api.receipt(review.id);
    expect(receipt.type.startsWith("image/")).toBe(true);
    const paid = await api.saveOrder(review.id, { status: "paid", note: "ok" });
    expect(paid.history.at(-1)).toMatchObject({ status: "paid", by: "admin" });
    expect((await api.summary()).reviewOrders).toBe(before.reviewOrders - 1);
    const lead = (await api.leads())[0]!;
    await api.removeLead(lead.id);
    expect((await api.leads()).some((l) => l.id === lead.id)).toBe(false);
  });

  it("serves uploaded images from the site's address", async () => {
    const api = landingApi(createAgentClient({ baseUrl: "https://tv.example/", token: "t" }));
    expect(api.mediaUrl({ name: "logo nuevo.png" })).toBe("https://tv.example/sitio/media/logo%20nuevo.png");
    expect(api.siteUrl).toBe("https://tv.example/");
    expect(api.mediaUrl({ name: "x.png", preview: "data:image/png;base64,AA" })).toBe("data:image/png;base64,AA");
  });
});
