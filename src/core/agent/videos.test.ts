import { describe, expect, it } from "vitest";
import { AgentError, createAgentClient, UNREACHABLE, type AgentClient } from "./api";
import { createDemoAgentTransport, DEMO_AGENT_TOKEN, DEMO_AGENT_URL } from "./demo";
import { isVideoFile, PIECE, SMALL_PIECE, videoOfAddress, videosApi } from "./videos";

const file = (size: number, name = "Promo.mov") => new File([new Uint8Array(size)], name);

describe("videos in a loop", () => {
  it("uploads, converts, plays and goes, in the demo", async () => {
    let now = 1_700_000_000_000;
    const client = createAgentClient({ baseUrl: DEMO_AGENT_URL, token: DEMO_AGENT_TOKEN, transport: createDemoAgentTransport(() => now) });
    const api = videosApi(client, async (ms) => { now += ms; });
    const seen: number[] = [];
    const sent = await api.upload(file(PIECE * 2 + 5), { quality: "light", onProgress: (n) => seen.push(n) });
    expect(sent).toMatchObject({ name: "Promo", state: "converting", received: PIECE * 2 + 5 });
    expect(seen).toEqual([49, 99, 100]);
    const made = await api.ready(sent.id);
    expect(made).toMatchObject({ state: "ready", height: 480 });
    expect(made!.finalSize!).toBeLessThan(made!.size);
    const { videos } = await api.list();
    expect(videoOfAddress(`${made!.url!.split("#")[0]}#rate=99`, videos)?.id).toBe(sent.id);
    expect(videoOfAddress("file:///srv/otro.ts", videos)).toBeUndefined();
    expect(await api.poster(sent.id)).toMatch(/^data:image/);
    expect(await api.toSlate(sent.id)).toMatch(/\.mts$/);
    await expect(api.remove(sent.id)).rejects.toMatchObject({ status: 404 });
  });

  it("goes on from what arrived when the network falls, and stops when it is taken away", async () => {
    const at: number[] = [];
    let here = 0;
    let gone = false;
    const video = () => ({ id: "v", state: here === 10 ? "queued" : "uploading", size: 10, received: here });
    const client = {
      baseUrl: "http://nodo.example",
      request: async (method: string) => (method === "GET" ? { videos: gone ? [] : [video()] } : video()),
      binary: async (_: string, path: string) => {
        at.push(Number(new URLSearchParams(path.split("?")[1]).get("offset")));
        if (gone) throw new AgentError(404, "", null);
        if (at.length === 1) {
          here = 4; // part of the piece came before the cut
          throw new AgentError(UNREACHABLE, "", null);
        }
        here = 10;
        return { json: async () => video() };
      },
    } as unknown as AgentClient;
    const api = videosApi(client, async () => undefined);
    expect((await api.upload(file(10), { quality: "normal" })).state).toBe("queued");
    expect(at).toEqual([0, 4]);
    here = 0;
    gone = true;
    await expect(api.upload(file(10), { quality: "normal" })).rejects.toMatchObject({ status: 404 });
  });

  it("sends smaller pieces when a proxy refuses the large ones", async () => {
    const sizes: number[] = [];
    let here = 0;
    const size = SMALL_PIECE + 10;
    const video = () => ({ id: "v", state: here === size ? "queued" : "uploading", size, received: here });
    const client = {
      baseUrl: "http://nodo.example",
      request: async () => video(),
      binary: async (_m: string, _p: string, part: Blob) => {
        sizes.push(part.size);
        if (part.size > SMALL_PIECE) throw new AgentError(413, "", null);
        here += part.size;
        return { json: async () => video() };
      },
    } as unknown as AgentClient;
    expect((await videosApi(client, async () => undefined).upload(file(size), { quality: "normal" })).state).toBe("queued");
    expect(sizes).toEqual([size, SMALL_PIECE, 10]);
  });

  it("knows a video by its name when the browser does not", () => {
    expect([isVideoFile({ type: "", name: "a.MKV" }), isVideoFile({ type: "video/x-msvideo", name: "a" }), isVideoFile({ type: "text/plain", name: "a.ts" })]).toEqual([true, true, false]);
  });
});
