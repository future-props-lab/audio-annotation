import type { ImportedAudioAnnotationSpeaker } from "./model";

export type SpeakerImportProject = {
  id: string;
  title: string;
  status?: string;
};

export interface SpeakerImportSource {
  listProjects(signal?: AbortSignal): Promise<SpeakerImportProject[]>;
  listSpeakers(
    projectId: string,
    signal?: AbortSignal,
  ): Promise<ImportedAudioAnnotationSpeaker[]>;
}
