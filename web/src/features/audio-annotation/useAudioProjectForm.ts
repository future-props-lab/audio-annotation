import { useLayoutEffect, useRef, useState } from "react";
import type { FileBrowserItem } from "@fpl/core-ui/files";
import { ApiError } from "@fpl/http-errors";
import { useTransferProgress } from "@fpl/transfer/react";
import {
  createAudioAnnotationProject,
  importAudioAnnotationProject,
  importAudioAnnotationTranscriptionJson,
  uploadSourceAudio,
  type ProjectWrite,
} from "./api";
import {
  defaultProjectTitle,
  initialTitle,
  initialSource,
  validateAudio,
  type AudioSource,
} from "./model/projectSource";
import type {
  AudioAnnotationImportFile,
  AudioAnnotationProject,
} from "./types";

type Upload = { file: File; operationId: string };
type Step = "selecting" | "creating";

function createProject(
  title: string,
  assetId: string,
  imported: AudioAnnotationImportFile | null,
  write: ProjectWrite,
) {
  if (!imported) return createAudioAnnotationProject(title, assetId, write);
  if (imported.kind === "future-props-transcription")
    return importAudioAnnotationTranscriptionJson(
      title,
      assetId,
      imported.recognition.text,
      imported.recognition.segments,
      write,
    );
  return importAudioAnnotationProject(
    title,
    assetId,
    {
      schema_version: "1.0",
      speakers: imported.speakers,
      custom_emotions: imported.custom_emotions ?? [],
      segments: imported.segments,
    },
    write,
  );
}

const uncertain = (cause: unknown) =>
  !(cause instanceof ApiError) || !cause.status || cause.status >= 500;

class UnconfirmedResult extends Error {}

/** One mounted form owns one source selection and one pending write at a time. */
export function useAudioProjectForm(
  imported: AudioAnnotationImportFile | null,
  onCreated: (project: AudioAnnotationProject) => void,
) {
  const [title, setTitle] = useState(() => initialTitle(imported));
  const [selected, setSelected] = useState<AudioSource | null>(() =>
    initialSource(imported),
  );
  const [error, setError] = useState<{
    message: string;
    tone: "warning" | "error";
  } | null>(null);
  const [busy, setBusy] = useState<Step | null>(null);
  const [retry, setRetry] = useState<Upload | null>(null);
  const [libraryVersion, refreshLibrary] = useState(0);
  const { run, progress } = useTransferProgress();
  const mounted = useRef(false);
  const active = useRef<AbortController | null>(null);
  const receipt = useRef<{
    title: string;
    assetId: string;
    operationId: string;
  } | null>(null);
  useLayoutEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      active.current?.abort();
    };
  }, []);

  async function perform(
    step: Step,
    operation: (signal: AbortSignal) => Promise<void>,
    parent?: AbortSignal,
  ) {
    if (!mounted.current || active.current || parent?.aborted) return;
    const controller = new AbortController();
    active.current = controller;
    const abort = () => controller.abort();
    parent?.addEventListener("abort", abort, { once: true });
    setError(null);
    setBusy(step);
    setRetry(null);
    try {
      await operation(controller.signal);
    } catch (cause) {
      if (controller.signal.aborted) return;
      // The library keeps its own selection and shows the failure inline.
      if (parent) throw cause;
      setError({
        message: cause instanceof Error ? cause.message : "操作失败，请重试",
        tone: cause instanceof UnconfirmedResult ? "warning" : "error",
      });
    } finally {
      parent?.removeEventListener("abort", abort);
      active.current = null;
      if (mounted.current) setBusy(null);
    }
  }

  function select(next: AudioSource) {
    setSelected(next);
    setTitle((current) =>
      current.trim() ? current : defaultProjectTitle(next.name),
    );
  }

  async function store(upload: Upload, signal: AbortSignal) {
    const { file, operationId } = upload;
    signal.throwIfAborted();
    validateAudio(file.size, file.type, file.name);
    setSelected(null);
    try {
      const stored = await run((onProgress) =>
        uploadSourceAudio(file, { operationId, signal, onProgress }),
      );
      signal.throwIfAborted();
      if (typeof stored?.id !== "string" || !stored.id.trim())
        throw new Error("上传回执缺少录音编号");
      select({
        id: stored.id,
        name:
          (typeof stored.display_name === "string" && stored.display_name) ||
          file.name,
      });
    } catch (cause) {
      if (!signal.aborted && uncertain(cause)) {
        setRetry(upload);
        throw new UnconfirmedResult(
          "上传结果未确认，请先核对文件库。重试将沿用同一次上传。",
        );
      }
      throw cause;
    }
  }

  function choose(
    [item]: FileBrowserItem[],
    parent: AbortSignal,
    read: (item: FileBrowserItem) => Promise<File>,
  ) {
    return perform(
      "selecting",
      async (signal) => {
        if (!item) return;
        validateAudio(item.size, item.mimeType, item.name);
        if (item.source !== "core") {
          select(item);
          return;
        }
        const file = await read(item);
        await store({ file, operationId: crypto.randomUUID() }, signal);
      },
      parent,
    );
  }

  function submit() {
    if (!selected) return;
    return perform("creating", async (signal) => {
      const name = title.trim() || defaultProjectTitle(selected.name);
      if (
        receipt.current?.assetId !== selected.id ||
        receipt.current.title !== name
      )
        receipt.current = {
          title: name,
          assetId: selected.id,
          operationId: crypto.randomUUID(),
        };
      const { operationId } = receipt.current;
      let project: AudioAnnotationProject;
      try {
        project = await createProject(name, selected.id, imported, {
          operationId,
          signal,
        });
        if (
          typeof project?.id !== "string" ||
          !project.id.trim() ||
          project.asset_id !== selected.id
        )
          throw new Error("任务回执与所选录音不符");
      } catch (cause) {
        if (uncertain(cause))
          throw new UnconfirmedResult(
            "创建结果未确认，请先核对任务列表。原样重试会沿用同一操作编号。",
          );
        throw cause;
      }
      if (!signal.aborted) onCreated(project);
    });
  }

  return {
    title,
    setTitle,
    selected,
    busy,
    progress,
    libraryVersion,
    error,
    choose,
    submit,
    upload: (file: File) =>
      perform("selecting", (signal) =>
        store({ file, operationId: crypto.randomUUID() }, signal),
      ),
    retryUpload: retry
      ? () =>
          perform("selecting", async (signal) => {
            await store(retry, signal);
            // Clear the failed picker notice after a successful explicit retry.
            refreshLibrary((version) => version + 1);
          })
      : undefined,
  };
}
