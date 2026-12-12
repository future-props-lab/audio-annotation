import type { TransferOptions } from "@fpl/transfer";
import type { components } from "@generated/api";
import { api, createUploadTransfer, unwrap } from "@platform/api/client";
import type {
  AnnotationSnapshot,
  AudioAnnotationProject,
  AudioAnnotationWaveform,
  PortableTranscriptionSegment,
} from "@features/audio-annotation/types";

export async function listAudioAnnotationProjects(query = "") {
  return unwrap(
    await api.GET("/v1/audio-annotation/projects", {
      params: { query: { query } },
    }),
  );
}

export async function getAudioAnnotationProject(projectId: string) {
  return unwrap(
    await api.GET("/v1/audio-annotation/projects/{project_id}", {
      params: { path: { project_id: projectId } },
    }),
  );
}

export type ProjectWrite = { operationId: string; signal: AbortSignal };

function projectWrite({ operationId, signal }: ProjectWrite) {
  return { signal, headers: { "X-FPL-Operation-ID": operationId } };
}

export async function uploadSourceAudio(
  file: File,
  options: ProjectWrite & TransferOptions,
) {
  const transfer = createUploadTransfer(options.onProgress);
  return unwrap(
    await api.POST("/v1/files", {
      ...projectWrite(options),
      fetch: transfer.fetch,
      body: { upload: file as unknown as string },
      bodySerializer() {
        const form = new FormData();
        form.set("upload", file);
        return transfer.capture(form);
      },
    }),
  );
}

export async function createAudioAnnotationProject(
  title: string,
  assetId: string,
  options: ProjectWrite,
) {
  return unwrap(
    await api.POST("/v1/audio-annotation/projects", {
      ...projectWrite(options),
      body: { title, asset_id: assetId },
    }),
  );
}

export async function importAudioAnnotationProject(
  title: string,
  assetId: string,
  document: AnnotationSnapshot,
  options: ProjectWrite,
) {
  return unwrap(
    await api.POST("/v1/audio-annotation/imports", {
      ...projectWrite(options),
      body: { title, asset_id: assetId, ...document },
    }),
  );
}

export async function importAudioAnnotationTranscriptionTask(
  taskId: string,
  title?: string,
) {
  return unwrap(
    await api.POST("/v1/audio-annotation/transcription-imports", {
      body: {
        source_kind: "task",
        task_id: taskId,
        title,
      },
    }),
  );
}

export async function importAudioAnnotationTranscriptionJson(
  title: string,
  assetId: string,
  text: string,
  segments: PortableTranscriptionSegment[],
  options: ProjectWrite,
) {
  return unwrap(
    await api.POST("/v1/audio-annotation/transcription-imports", {
      ...projectWrite(options),
      body: {
        source_kind: "json",
        title,
        asset_id: assetId,
        text,
        segments,
      },
    }),
  );
}

export async function renameAudioAnnotationProject(
  project: AudioAnnotationProject,
  title: string,
) {
  return unwrap(
    await api.PATCH("/v1/audio-annotation/projects/{project_id}", {
      params: { path: { project_id: project.id } },
      body: { expected_revision: project.revision, title },
    }),
  );
}

export async function deleteAudioAnnotationProject(
  project: AudioAnnotationProject,
) {
  return unwrap(
    await api.DELETE("/v1/audio-annotation/projects/{project_id}", {
      params: {
        path: { project_id: project.id },
        query: { expected_revision: project.revision },
      },
    }),
  );
}

export async function getAudioAnnotationDocument(projectId: string) {
  return unwrap(
    await api.GET("/v1/audio-annotation/projects/{project_id}/document", {
      params: { path: { project_id: projectId } },
    }),
  );
}

export async function putAudioAnnotationDocument(
  projectId: string,
  expectedRevision: number,
  document: AnnotationSnapshot,
) {
  return unwrap(
    await api.PUT("/v1/audio-annotation/projects/{project_id}/document", {
      params: { path: { project_id: projectId } },
      body: { expected_revision: expectedRevision, ...document },
    }),
  );
}

export async function getAudioAnnotationWaveform(projectId: string) {
  return unwrap(
    await api.GET("/v1/audio-annotation/projects/{project_id}/waveform", {
      params: { path: { project_id: projectId } },
    }),
  );
}

export async function putAudioAnnotationWaveform(
  projectId: string,
  waveform: AudioAnnotationWaveform,
  peaks: number[][],
) {
  return unwrap(
    await api.PUT("/v1/audio-annotation/projects/{project_id}/waveform", {
      params: { path: { project_id: projectId } },
      body: {
        expected_revision: waveform.revision,
        duration_ms: waveform.duration_ms,
        peaks,
      },
    }),
  );
}

export async function getAudioAnnotationTranscriptionOptions() {
  return unwrap(await api.GET("/v1/model-test/transcription-options"));
}

export async function transcribeAudioAnnotationSegment(
  projectId: string,
  input: {
    wav: Blob;
    modelId: string;
    segmentId: string;
    startMs: number;
    endMs: number;
    languageTag: string | null;
    targetLanguageTag: string | null;
  },
  transfer: TransferOptions = {},
) {
  const uploadTransfer = createUploadTransfer(transfer.onProgress);

  return unwrap(
    await api.POST(
      "/v1/audio-annotation/projects/{project_id}/segment-transcriptions",
      {
        fetch: uploadTransfer.fetch,
        params: { path: { project_id: projectId } },
        body: {
          upload: input.wav as unknown as string,
          model_id: input.modelId,
          segment_id: input.segmentId,
          start_ms: input.startMs,
          end_ms: input.endMs,
          language_tag: input.languageTag,
          target_language_tag: input.targetLanguageTag,
        },
        bodySerializer() {
          const form = new FormData();
          form.set("upload", input.wav, `segment-${input.segmentId}.wav`);
          form.set("model_id", input.modelId);
          form.set("segment_id", input.segmentId);
          form.set("start_ms", String(input.startMs));
          form.set("end_ms", String(input.endMs));
          if (input.languageTag) form.set("language_tag", input.languageTag);
          if (input.targetLanguageTag)
            form.set("target_language_tag", input.targetLanguageTag);
          return uploadTransfer.capture(form);
        },
      },
    ),
  );
}

export type AudioAnnotationImportBody =
  components["schemas"]["AudioAnnotationImportIn"];
