/** A playback rejection belongs to the waveform instance that issued it. */
export function runWaveformPlayback<T>(
  current: () => T | null,
  start: (instance: T) => Promise<void>,
  onError: (message: string) => void,
  fallback: string,
): void {
  const instance = current();
  if (!instance) return;
  const report = (error: unknown) => {
    if (current() !== instance) return;
    onError(error instanceof Error ? error.message : fallback);
  };
  try {
    void start(instance).catch(report);
  } catch (error) {
    report(error);
  }
}
