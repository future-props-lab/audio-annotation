// @vitest-environment jsdom
import { act, StrictMode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { AudioWaveform } from "../src/features/audio-annotation/AudioWaveform";

const mocks = vi.hoisted(() => ({ fetch: vi.fn(), instances: [] as any[], contexts: [] as any[], decode: vi.fn() }));
vi.mock("@platform/api/client", () => ({ fetchApiBlob: mocks.fetch }));
vi.mock("@shared/ui/LoadingState", () => ({ LoadingState: () => <div>loading</div> }));
vi.mock("wavesurfer.js", () => ({ default: { create: () => {
  const instance = { on: vi.fn(() => vi.fn()), registerPlugin: vi.fn((plugin) => plugin), loadBlob: vi.fn(async () => {}),
    getDecodedData: vi.fn(() => ({ length: 48_000 })), destroy: vi.fn() };
  mocks.instances.push(instance); return instance;
} } }));
vi.mock("wavesurfer.js/dist/plugins/regions.esm.js", () => ({ default: { create: () => ({ on: vi.fn(() => vi.fn()), getRegions: () => [] }) } }));
vi.mock("wavesurfer.js/dist/plugins/timeline.esm.js", () => ({ default: { create: () => ({}) } }));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
function deferred<T>() {
  let resolve!: (value: T) => void, reject!: (reason: unknown) => void;
  const promise = new Promise<T>((ok, bad) => { resolve = ok; reject = bad; });
  return { promise, resolve, reject };
}
let root: Root, host: HTMLDivElement;
let callbacks: Record<string, ReturnType<typeof vi.fn>>;
const blob = () => new Blob(["audio"], { type: "audio/wav" });
async function settle(action: () => void) {
  await act(async () => { action(); await Promise.resolve(); await Promise.resolve(); });
}
async function render(assetId: string, peaks: number[][] = [], strict = false) {
  const props = { assetId, durationMs: 1000, peaks, segments: [], speakers: [], selectedId: null, focusSelectionMode: false,
    ...callbacks } as unknown as Parameters<typeof AudioWaveform>[0];
  const element = <AudioWaveform {...props} />;
  await act(async () => root.render(strict ? <StrictMode>{element}</StrictMode> : element));
}
beforeEach(() => {
  mocks.fetch.mockReset(); mocks.instances.length = 0; mocks.contexts.length = 0; mocks.decode.mockReset();
  callbacks = Object.fromEntries(["onSelect", "onUpdate", "onCreate", "onTime", "onPlayState", "onViewport", "onFocusRange", "onReadyPeaks", "onAudioReady", "onError"].map(key => [key, vi.fn()]));
  host = document.body.appendChild(document.createElement("div")); root = createRoot(host);
  class Context {
    decodeAudioData = mocks.decode;
    close = vi.fn(async () => {});
    constructor() { mocks.contexts.push(this); }
  }
  vi.stubGlobal("AudioContext", Context);
});
afterEach(() => { act(() => root.unmount()); host.remove(); vi.unstubAllGlobals(); });

it("does not load a late old response into the destroyed waveform after asset change", async () => {
  const old = deferred<Blob>(), current = deferred<Blob>();
  mocks.fetch.mockReturnValueOnce(old.promise).mockReturnValueOnce(current.promise);
  await render("old"); const first = mocks.instances[0];
  await render("current"); expect(first.destroy).toHaveBeenCalledOnce();
  await settle(() => old.resolve(blob()));
  expect(first.loadBlob).not.toHaveBeenCalled();
  expect(mocks.fetch.mock.calls[0][1].signal.aborted).toBe(true);
  await settle(() => current.resolve(blob()));
  expect(mocks.instances[1].loadBlob).toHaveBeenCalledOnce();
  expect(callbacks.onError).not.toHaveBeenCalled();
  expect(callbacks.onAudioReady.mock.calls.filter(([ready]) => ready === true)).toHaveLength(1);
});
it("unmount aborts its pending read and suppresses its delayed failure", async () => {
  const pending = deferred<Blob>(); mocks.fetch.mockReturnValue(pending.promise);
  await render("old"); act(() => root.unmount()); root = createRoot(host);
  await settle(() => pending.reject(new Error("old response failed")));
  expect(callbacks.onError).not.toHaveBeenCalled();
  expect(mocks.fetch.mock.calls[0][1].signal.aborted).toBe(true);
  expect(mocks.instances[0].loadBlob).not.toHaveBeenCalled();
});
it("does not report a previous waveform load rejection through the new asset callbacks", async () => {
  const pending = deferred<void>(); mocks.fetch.mockResolvedValue(blob());
  await render("old");
  // A second old load is prepared explicitly while its first network body is deferred.
  const oldBody = deferred<Blob>(); mocks.fetch.mockReturnValueOnce(oldBody.promise);
  await render("loading"); const oldWaveform = mocks.instances[1];
  oldWaveform.loadBlob.mockReturnValueOnce(pending.promise);
  await settle(() => oldBody.resolve(blob()));
  expect(oldWaveform.loadBlob).toHaveBeenCalledOnce();
  const nextBody = deferred<Blob>(); mocks.fetch.mockReturnValueOnce(nextBody.promise);
  await render("new");
  await settle(() => pending.reject(new Error("destroyed decoder failed")));
  expect(callbacks.onError).not.toHaveBeenCalled();
});
it("finishes an already started old explicit decode without publishing old readiness", async () => {
  const body = deferred<Blob>(), decoded = deferred<AudioBuffer>();
  mocks.fetch.mockReturnValueOnce(body.promise).mockReturnValue(new Promise(() => {}));
  mocks.decode.mockReturnValue(decoded.promise);
  const audio = { arrayBuffer: async () => new ArrayBuffer(8) } as Blob;
  await render("old", [[0, 1]]); await settle(() => body.resolve(audio));
  expect(mocks.contexts).toHaveLength(1);
  await render("new");
  await settle(() => decoded.resolve({ length: 48_000 } as AudioBuffer));
  expect(mocks.contexts[0].close).toHaveBeenCalledOnce();
  expect(callbacks.onAudioReady.mock.calls.filter(([ready]) => ready === true)).toHaveLength(0);
  expect(callbacks.onError).not.toHaveBeenCalled();
});
it("reports an active network failure once", async () => {
  mocks.fetch.mockRejectedValue(new Error("current network failed"));
  await render("current");
  expect(callbacks.onError).toHaveBeenCalledOnce();
  expect(callbacks.onError).toHaveBeenCalledWith("current network failed");
});
it("reports an active decoder failure once", async () => {
  const body = deferred<Blob>(); mocks.fetch.mockReturnValue(body.promise);
  await render("current"); mocks.instances[0].loadBlob.mockRejectedValueOnce(new Error("current decode failed"));
  await settle(() => body.resolve(blob()));
  expect(callbacks.onError).toHaveBeenCalledOnce();
  expect(callbacks.onError).toHaveBeenCalledWith("current decode failed");
});
it("StrictMode replay never loads the aborted first instance when its body arrives late", async () => {
  const old = deferred<Blob>(), current = deferred<Blob>(); mocks.fetch.mockReturnValueOnce(old.promise).mockReturnValueOnce(current.promise);
  await render("same", [], true); expect(mocks.instances).toHaveLength(2);
  await settle(() => old.resolve(blob()));
  expect(mocks.instances[0].loadBlob).not.toHaveBeenCalled();
  expect(mocks.fetch.mock.calls[0][1].signal.aborted).toBe(true);
  await settle(() => current.resolve(blob()));
  expect(mocks.instances[1].loadBlob).toHaveBeenCalledOnce();
  expect(callbacks.onAudioReady.mock.calls.filter(([ready]) => ready === true)).toHaveLength(1);
});
