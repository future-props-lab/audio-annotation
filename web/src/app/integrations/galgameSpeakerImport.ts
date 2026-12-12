import { api, unwrap } from "@platform/api/client";
import type { SpeakerImportSource } from "@features/audio-annotation/speakerImportSource";

// Legacy stories without themeColor use the character's original position,
// not the position in the target annotation's speaker list.
const legacyColors = [
  "#E75B55",
  "#4AA3DF",
  "#46B978",
  "#A56DE2",
  "#E59B3D",
  "#D85E9D",
  "#32A6A0",
  "#7586E5",
];

export const galgameSpeakerImportSource: SpeakerImportSource = {
  async listProjects(signal) {
    const result = await unwrap(
      await api.GET("/v1/galgame-workshop/projects", { signal }),
    );
    return result.items.map(({ id, title, status }) => ({ id, title, status }));
  },
  async listSpeakers(projectId, signal) {
    const result = await unwrap(
      await api.GET("/v1/galgame-workshop/projects/{project_id}/story", {
        params: { path: { project_id: projectId } },
        signal,
      }),
    );
    return (result.document.characters ?? []).map(
      ({ id, name, themeColor }, index) => ({
        id,
        name,
        color: themeColor ?? legacyColors[index % legacyColors.length],
      }),
    );
  },
};
