import {
  AUDIO_ANNOTATION_DEFINITION,
  type ApplicationDefinition,
} from "@features/applications";
import { Mic2 } from "lucide-react";
import type { WorkshopModule } from "@fpl/navigation";

const definition = {
  definition: AUDIO_ANNOTATION_DEFINITION,
  supportsProjects: true,
  shell: "audio-annotation",
  shellConfig: {
    className: "audio-annotation-shell",
    brandClassName: "audio-annotation-brand",
    subtitle: "Audio Annotation",
    backSubtitle: "录音标注工坊",
    navigation: [
      {
        page: "audio-annotation-projects",
        label: "标注项目",
        icon: Mic2,
        activePages: ["audio-annotation-projects", "audio-annotation-editor"],
      },
    ],
  },
  matchPath(path: string) {
    const match = path.match(
      /^\/apps\/audio-annotation\/projects\/([^/]+)\/?$/,
    );
    if (match)
      return {
        page: "audio-annotation-editor",
        projectId: decodeURIComponent(match[1]),
      };
    if (/^\/apps\/audio-annotation\/?$/.test(path))
      return { page: "audio-annotation-projects" };
    return undefined;
  },
  pathFor(page: string, id?: string) {
    if (page === "audio-annotation-editor" && id)
      return `/apps/audio-annotation/projects/${encodeURIComponent(id)}`;
    if (page === "audio-annotation-projects") return "/apps/audio-annotation";
    return undefined;
  },
  pages: {
    projects: () =>
      import("./AudioAnnotationProjectsPage").then((module) => ({
        default: module.AudioAnnotationProjectsPage,
      })),
    editor: () =>
      import("./AudioAnnotationEditorPage").then((module) => ({
        default: module.AudioAnnotationEditorPage,
      })),
  },
} as const;

export const AUDIO_ANNOTATION_MODULE =
  definition satisfies WorkshopModule<ApplicationDefinition>;
