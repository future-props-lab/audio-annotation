import type { components } from "@generated/api";

export type AudioAnnotationProject =
  components["schemas"]["AudioAnnotationProjectOut"];
export type AudioAnnotationDocument =
  components["schemas"]["AudioAnnotationDocumentOut"];
export type AudioAnnotationSpeaker =
  components["schemas"]["AudioAnnotationSpeaker"];
export type AudioAnnotationSegment =
  components["schemas"]["AudioAnnotationSegment"];
export type AudioAnnotationLocalizedText =
  components["schemas"]["AudioAnnotationLocalizedText"];
export type AudioAnnotationWaveform =
  components["schemas"]["AudioAnnotationWaveformOut"];
export type AudioAnnotationTranscriptionOption =
  components["schemas"]["ModelTestTranscriptionOptionOut"];
export type AudioAnnotationSegmentTranscription =
  components["schemas"]["AudioAnnotationSegmentTranscriptionOut"];

export type AnnotationSnapshot = Pick<
  AudioAnnotationDocument,
  "schema_version" | "speakers" | "custom_emotions" | "segments"
>;

export type AnnotationProjectFile = AnnotationSnapshot & {
  kind: "future-props-audio-annotation";
  exported_at: string;
  project: {
    title: string;
    duration_ms: number;
    source: {
      asset_id: string;
      display_name: string;
      original_filename: string;
      mime_type: string;
      byte_size: number;
    };
  };
};

export type PortableTranscriptionSegment =
  components["schemas"]["AudioAnnotationTranscriptionSegmentIn"];

// The file reader only relies on the portable fields it validates. Model
// test metadata belongs to the exporter and can vary between versions.
export type PortableTranscriptionFile = {
  kind: "future-props-transcription";
  schema_version: "1.0" | "1.1";
  source: {
    kind: "upload" | "library";
    filename: string;
    mime_type: string;
    byte_size: number;
  };
  recognition: {
    text: string;
    segments: PortableTranscriptionSegment[];
  };
};

export type AudioAnnotationImportFile =
  AnnotationProjectFile | PortableTranscriptionFile;
