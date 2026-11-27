import {
  browserFile,
  browserJson,
  createFileBrowserAdapter,
  referencedBrowserFiles,
  type FileBrowserItem,
  type FileBrowserPage,
} from "@fpl/core-ui/files";
import { requestApi } from "@platform/api/client";
type Row = Record<string, unknown>;
const read = <T>(path: string, signal?: AbortSignal) =>
  browserJson<T>(requestApi, path, { signal });
const write = (
  path: string,
  method: string,
  body?: unknown,
  signal?: AbortSignal,
) =>
  browserJson(requestApi, path, {
    method,
    signal,
    ...(body
      ? {
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(body),
        }
      : {}),
  });
const projects = async (signal?: AbortSignal) =>
  (
    await read<{ items: Array<{ id: string; title?: string; name?: string }> }>(
      "/v1/app/file-projects",
      signal,
    )
  ).items.map((p) => ({ id: p.id, title: p.title || p.name || p.id }));
export const fileBrowser = createFileBrowserAdapter({
  id: "audio-annotation",
  request: requestApi,
  projects,
  projectFiles: {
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
  },
});
