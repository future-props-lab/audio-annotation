import {
  browserFile,
  createFileBrowserAdapter,
  type FileBrowserPage,
} from "@fpl/core-ui/files";
import { requestApi } from "@platform/api/client";

type Row = Record<string, unknown>;
export const fileBrowser = createFileBrowserAdapter({
  id: "audio-annotation",
  request: requestApi,
  projectFiles: ({ read }) => ({
    async browse(projectId, signal): Promise<FileBrowserPage> {
      const project = await read<Row>(
        `/v1/audio-annotation/projects/${encodeURIComponent(projectId)}`,
        signal,
      );
      const item = browserFile(
        {
          id: project.asset_id,
          name: project.asset_display_name || project.original_filename,
          mime_type: project.mime_type,
          byte_size: project.byte_size,
          updated_at: project.updated_at,
        },
        "project",
        projectId,
      );
      return {
        items: [
          { ...item, canRename: false, canMove: false, canRemove: false },
        ],
        breadcrumbs: [],
      };
    },
  }),
});
