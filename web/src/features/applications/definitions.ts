import { Mic2 } from "lucide-react";
import type { components } from "@generated/api";

export const AUDIO_ANNOTATION_DEFINITION = {
  id: "audio-annotation",
  serviceId: "annotation" satisfies components["schemas"]["ServiceId"],
  name: "录音标注工坊",
  category: "productivity",
  description: "切分录音、配置说话人与情绪，逐段转写并导出字幕与片段。",
  capabilities: ["音频切分", "说话人", "语音识别", "字幕导出"],
  path: "/apps/audio-annotation",
  icon: Mic2,
  brandImage: "/brand/audio-annotation-mark.png",
} as const;

export type ApplicationDefinition = typeof AUDIO_ANNOTATION_DEFINITION;

// Conversation groups only display a workshop name and its local mark.
function workshop(id: string, name: string) {
  return { id, name, brandImage: `/brand/${id}-mark.png` };
}

export const APPLICATION_DEFINITIONS = [
  workshop("presentation-workshop", "演示工坊"),
  workshop("thought-workshop", "思绪工坊"),
  workshop("interview-assistant", "面试助手"),
  workshop("visual-workshop", "视觉创作工坊"),
  workshop("galgame-workshop", "Galgame 工坊"),
  workshop("video-editor", "视频剪辑工坊"),
  workshop("motion-compositor", "特效制作工坊"),
  AUDIO_ANNOTATION_DEFINITION,
  workshop("director-desk", "导演台"),
  workshop("spreadsheet-workshop", "表格工坊"),
] as const;
