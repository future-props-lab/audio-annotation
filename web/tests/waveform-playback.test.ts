import { expect, it, vi } from "vitest";
import { runWaveformPlayback } from "../src/features/audio-annotation/waveformPlayback";

it("reports a current asynchronous rejection once", async () => {
  const instance = {}, error = vi.fn();
  runWaveformPlayback(() => instance, () => Promise.reject(new Error("playback refused")), error, "fallback");
  await Promise.resolve(); expect(error).toHaveBeenCalledExactlyOnceWith("playback refused");
});
it("reports synchronous failure and non-Error rejection using the fallback", async () => {
  const instance = {}, error = vi.fn();
  runWaveformPlayback(() => instance, () => { throw new Error("sync"); }, error, "fallback");
  runWaveformPlayback(() => instance, () => Promise.reject("refused"), error, "fallback");
  await Promise.resolve(); expect(error.mock.calls).toEqual([["sync"], ["fallback"]]);
});
it("does not report a discarded instance's delayed failure", async () => {
  let current: object | null = {}, reject!: (error: Error) => void;
  const error = vi.fn(), promise = new Promise<void>((_, no) => { reject = no; });
  runWaveformPlayback(() => current, () => promise, error, "fallback");
  current = {}; reject(new Error("old")); await Promise.resolve(); expect(error).not.toHaveBeenCalled();
});
it("does not report after waveform cleanup", async () => {
  let current: object | null = {}, reject!: (error: Error) => void;
  const error = vi.fn(), promise = new Promise<void>((_, no) => { reject = no; });
  runWaveformPlayback(() => current, () => promise, error, "fallback");
  current = null; reject(new Error("old")); await Promise.resolve(); expect(error).not.toHaveBeenCalled();
});
it("keeps normal playback and unavailable waveform silent", async () => {
  const start = vi.fn(() => Promise.resolve()), error = vi.fn(), instance = {};
  runWaveformPlayback(() => null, start, error, "fallback"); expect(start).not.toHaveBeenCalled();
  runWaveformPlayback(() => instance, start, error, "fallback"); await Promise.resolve();
  expect(start).toHaveBeenCalledExactlyOnceWith(instance); expect(error).not.toHaveBeenCalled();
});
