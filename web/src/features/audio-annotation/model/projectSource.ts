import type { AudioAnnotationImportFile } from "../types";
import { MAX_AUDIO_BYTES } from "./limits";

export type AudioSource = { id: string; name: string };

// Keep the automatic title within the API's 120-code-point limit.
export function defaultProjectTitle(name: string) {
  return Array.from(name.trim()).slice(0, 120).join("") || "录音标注";
}

export function initialTitle(imported: AudioAnnotationImportFile | null) {
  if (!imported) return "";
  if (imported.kind === "future-props-audio-annotation")
    return defaultProjectTitle(imported.project.title);
  return defaultProjectTitle(imported.source.filename.replace(/\.[^.]+$/, ""));
}

export function initialSource(imported: AudioAnnotationImportFile | null) {
  if (imported?.kind !== "future-props-audio-annotation") return null;
  const source = imported.project.source;
  return source.asset_id
    ? {
        id: source.asset_id,
        name: source.display_name || source.original_filename,
      }
    : null;
}

export function validateAudio(size: number, mimeType: string, name: string) {
  if (size > MAX_AUDIO_BYTES) throw new Error("录音不能超过 100 MiB");
  if (!mimeType.startsWith("audio/") && !/\.(mp3|wav|m4a|ogg)$/i.test(name))
    throw new Error("请选择 MP3、WAV、M4A 或 OGG 录音");
}
