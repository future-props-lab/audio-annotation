// @vitest-environment jsdom
import { act, StrictMode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { AccountAccessProvider } from "@platform/auth/AccountAccess";
import { parseAudioAnnotationImportFile } from "@features/audio-annotation/model/portableFiles";
import { ApiError } from "@fpl/http-errors";
import { AudioAnnotationProjectDialog } from "@features/audio-annotation/AudioAnnotationProjectDialog";
import type { AudioAnnotationImportFile } from "@features/audio-annotation/types";
import type { FileBrowserItem } from "@fpl/core-ui/files";

const port = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  created: vi.fn(),
  close: vi.fn(),
}));
vi.mock("@platform/api/client", () => ({
  api: { GET: port.get, POST: port.post },
  unwrap: (value: unknown) => value,
  createUploadTransfer: () => ({
    capture: (form: FormData) => form,
    fetch: vi.fn(),
  }),
}));
type Choose = (
  items: FileBrowserItem[],
  signal: AbortSignal,
  read: (item: FileBrowserItem) => Promise<File>,
) => Promise<void>;
let choose: Choose;
vi.mock("@shared/ui/LibraryAttachmentPicker", () => ({
  LibraryBrowser: ({ onSelect }: { onSelect: Choose }) => {
    choose = onSelect;
    return null;
  },
}));

const item: FileBrowserItem = {
  key: "one",
  id: "asset",
  name: "原声.wav",
  type: "file",
  source: "application",
  mimeType: "audio/wav",
  kind: "audio",
  size: 10,
};
const local = () => new File(["silent"], "合成.wav", { type: "audio/wav" });
const written = { id: "uploaded", display_name: "合成.wav" };
const result = { id: "task", asset_id: item.id };
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let cache: QueryClient, root: Root, host: HTMLDivElement;
beforeEach(() => {
  vi.resetAllMocks();
  port.get.mockResolvedValue({ items: [] });
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
  cache = new QueryClient({ defaultOptions: { queries: { retry: false } } });
});
afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
  cache.clear();
});

async function show(
  owner = "A",
  writable = true,
  open = true,
  imported: AudioAnnotationImportFile | null = null,
) {
  await act(async () =>
    root.render(
      <StrictMode>
        <QueryClientProvider client={cache}>
          <AccountAccessProvider
            userId={owner}
            permissions={writable ? ["content.write"] : []}
          >
            <AudioAnnotationProjectDialog
              open={open}
              imported={imported}
              onCreated={port.created}
              onClose={port.close}
            />
          </AccountAccessProvider>
        </QueryClientProvider>
      </StrictMode>,
    ),
  );
}
function button(label: string) {
  const found = Array.from(host.querySelectorAll("button")).find((b) =>
    b.textContent?.includes(label),
  );
  if (!found) throw new Error("Missing button " + label);
  return found;
}
const title = () =>
  host.querySelector<HTMLInputElement>(".annotation-field input")!;
const upload = async (file: File) => {
  const input = host.querySelector<HTMLInputElement>('input[type="file"]')!;
  Object.defineProperty(input, "files", { configurable: true, value: [file] });
  await act(async () => {
    input.dispatchEvent(new Event("change", { bubbles: true }));
  });
};
const pick = async (
  source: FileBrowserItem["source"] = "application",
  read = vi.fn(async () => local()),
) => {
  const signal = new AbortController().signal;
  await act(async () => {
    await choose([{ ...item, source }], signal, read);
  });
  return read;
};

it("uses the chosen application asset without listing the library or re-uploading it", async () => {
  await show();
  port.post.mockResolvedValue(result);
  const read = await pick();
  expect(read).not.toHaveBeenCalled();
  expect(title().value).toBe(item.name);
  expect(port.get).not.toHaveBeenCalled();
  await act(async () => {
    button("创建并打开").click();
  });
  expect(port.post).toHaveBeenCalledTimes(1);
  expect(port.post.mock.calls[0][0]).toBe("/v1/audio-annotation/projects");
  expect(port.post.mock.calls[0][1].body).toEqual({
    title: item.name,
    asset_id: item.id,
  });
  expect(port.created).toHaveBeenCalledTimes(1);
});

it("closing and reopening during an upload aborts it and rejects its late receipt", async () => {
  const pending = Promise.withResolvers<typeof written>();
  port.post.mockReturnValue(pending.promise);
  await show();
  await upload(local());
  const request = port.post.mock.calls[0][1];
  await show("A", true, false);
  await show();
  await act(async () => pending.resolve(written));
  expect(request.signal?.aborted).toBe(true);
  expect(title().value).toBe("");
  expect(button("创建并打开").disabled).toBe(true);
});

it("cannot attach a Core read after access is revoked and restored for the same user", async () => {
  const read = Promise.withResolvers<File>();
  await show();
  const old = choose;
  let pending!: Promise<void>;
  const signal = new AbortController().signal;
  await act(async () => {
    pending = old(
      [{ ...item, source: "core" }],
      signal,
      () => read.promise,
    ).catch(() => {});
  });
  await show("A", false);
  expect(host.querySelector('[role="dialog"]')).toBeNull();
  await show();
  await act(async () => {
    read.resolve(local());
    await pending;
    await old([item], signal, vi.fn()).catch(() => {});
  });
  expect(port.post).not.toHaveBeenCalled();
  expect(title().value).toBe("");
});

it("sends one project write for two immediate clicks and never navigates a new owner", async () => {
  const pending = Promise.withResolvers<typeof result>();
  port.post.mockReturnValue(pending.promise);
  await show();
  await pick("project");
  await act(async () => {
    button("创建并打开").click();
    button("创建并打开").click();
  });
  await show("B");
  await act(async () => pending.resolve(result));
  expect(port.post).toHaveBeenCalledTimes(1);
  expect(port.created).not.toHaveBeenCalled();
  expect(title().value).toBe("");
});

it("reuses the create request id only for a matching manual retry", async () => {
  await show();
  await pick();
  port.post
    .mockRejectedValueOnce(new TypeError("interrupted"))
    .mockRejectedValueOnce(new ApiError("unconfirmed", {}, 503))
    .mockResolvedValueOnce(result);
  const submit = () =>
    act(async () => {
      button("创建并打开").click();
    });
  await submit();
  expect(port.post).toHaveBeenCalledTimes(1);
  expect(host.textContent).toContain("未确认");
  await submit();
  await act(async () => {
    Object.getOwnPropertyDescriptor(
      HTMLInputElement.prototype,
      "value",
    )!.set!.call(title(), "第二版");
    title().dispatchEvent(new Event("input", { bubbles: true }));
  });
  await submit();
  const ids = port.post.mock.calls.map(
    ([, input]) => input.headers["X-FPL-Operation-ID"],
  );
  expect(ids).toHaveLength(3);
  expect(ids[0]).toBeTruthy();
  expect(ids[1]).toBe(ids[0]);
  expect(ids[2]).not.toBe(ids[0]);
  expect(port.created).toHaveBeenCalledTimes(1);
});

it("keeps the full recording summary separate from warnings and clears stale feedback during retry", async () => {
  await show();
  const name = "访谈-" + "a".repeat(140) + ".wav";
  await act(async () => {
    await choose([{ ...item, name }], new AbortController().signal, vi.fn());
  });
  const pending = Promise.withResolvers<typeof result>();
  port.post
    .mockRejectedValueOnce(new ApiError("unavailable", {}, 503))
    .mockReturnValueOnce(pending.promise);
  await act(async () => button("创建并打开").click());
  const summary = host.querySelector('[role="status"]');
  const warning = host.querySelector('[role="alert"]');
  expect(summary?.textContent).toBe("已选录音 " + name);
  expect(warning?.textContent).toContain("请先核对任务列表");
  expect(warning?.getAttribute("data-tone")).toBe("warning");
  await act(async () => button("创建并打开").click());
  expect(button("正在创建").disabled).toBe(true);
  expect(host.querySelector('[role="alert"]')).toBeNull();
  expect(host.querySelector('[role="status"]')?.textContent).toBe(
    "已选录音 " + name,
  );
  await act(async () => pending.resolve(result));
});

it("retries only an uncertain upload without reading the Core file again", async () => {
  await show();
  port.post
    .mockRejectedValueOnce(new TypeError("lost reply"))
    .mockResolvedValueOnce(written);
  const read = vi.fn(async () => local());
  await act(async () => {
    await expect(
      choose([{ ...item, source: "core" }], new AbortController().signal, read),
    ).rejects.toThrow("上传结果未确认");
  });
  expect(port.post).toHaveBeenCalledTimes(1);
  expect(button("创建并打开").disabled).toBe(true);
  await act(async () => {
    button("重试上传").click();
  });
  expect(port.post).toHaveBeenCalledTimes(2);
  const [[path, first], [, retry]] = port.post.mock.calls;
  expect(path).toBe("/v1/files");
  expect(first.headers["X-FPL-Operation-ID"]).toBeTruthy();
  expect(retry.headers).toEqual(first.headers);
  expect(first.bodySerializer(first.body).get("upload").name).toBe("合成.wav");
  expect(read).toHaveBeenCalledTimes(1);
  expect(title().value).toBe(written.display_name);
  expect(button("创建并打开").disabled).toBe(false);
});

it("refuses an unconfirmed upload or a project for a different recording", async () => {
  await show();
  port.post
    .mockResolvedValueOnce({ id: " " })
    .mockResolvedValueOnce(written)
    .mockResolvedValueOnce({ id: "other", asset_id: "unrelated" })
    .mockResolvedValueOnce({ asset_id: written.id })
    .mockResolvedValueOnce({ ...result, asset_id: written.id });
  await upload(local());
  expect(button("创建并打开").disabled).toBe(true);
  expect(host.textContent).toContain("上传结果未确认");
  expect(host.querySelector('[role="alert"]')?.getAttribute("data-tone")).toBe(
    "warning",
  );
  expect(host.querySelector('[role="status"]')).toBeNull();
  await act(async () => {
    button("重试上传").click();
  });
  for (let i = 0; i < 2; i++) {
    await act(async () => {
      button("创建并打开").click();
    });
    expect(port.created).not.toHaveBeenCalled();
    expect(host.textContent).toContain("创建结果未确认");
  }
  await act(async () => {
    button("创建并打开").click();
  });
  const keys = port.post.mock.calls.map(
    ([, value]) => value.headers["X-FPL-Operation-ID"],
  );
  expect(keys).toEqual([keys[0], keys[0], keys[2], keys[2], keys[2]]);
  expect(port.created).toHaveBeenCalledTimes(1);
});

it("validates the size and file kind before uploading or reading a borrowed recording", async () => {
  await show();
  const file = local();
  Object.defineProperty(file, "size", { value: 100 * 1024 * 1024 + 1 });
  await upload(file);
  expect(host.textContent).toContain("100 MiB");
  expect(host.querySelector('[role="alert"]')?.getAttribute("data-tone")).toBe(
    "error",
  );
  await upload(new File(["text"], "bad.txt", { type: "text/plain" }));
  expect(host.textContent).toContain("请选择 MP3");
  const read = vi.fn();
  await act(async () => {
    await expect(
      choose(
        [{ ...item, source: "core", size: file.size }],
        new AbortController().signal,
        read,
      ),
    ).rejects.toThrow("100 MiB");
  });
  expect(read).not.toHaveBeenCalled();
  expect(port.post).not.toHaveBeenCalled();
});

it.each(["1.0", "1.1"])(
  "anchors transcription JSON %s to the chosen audio and sends only annotation fields",
  async (version) => {
    const segments = [
      { start_ms: 0, end_ms: 90, speaker: "A", text: "短" },
      { start_ms: 100, end_ms: 750, speaker: "B", text: "长" },
    ];
    const original =
      version === "1.0"
        ? segments
        : segments.map((segment) => ({
            ...segment,
            translation: "translation",
            speaker_candidates: ["A", "B"],
            is_overlap: true,
          }));
    const imported = parseAudioAnnotationImportFile({
      kind: "future-props-transcription",
      schema_version: version,
      source: {
        kind: "library",
        asset_id: "unused",
        filename: "访谈.wav",
        mime_type: "audio/wav",
        byte_size: 12,
      },
      recognition: { text: "短长", segments: original },
    });
    await show("A", true, true, imported);
    expect(title().value).toBe("访谈");
    expect(host.querySelector('[role="note"]')?.textContent).toContain("1 个");
    expect(button("导入并打开").disabled).toBe(true);
    await pick();
    port.post.mockResolvedValue(result);
    await act(async () => {
      button("导入并打开").click();
    });
    expect(port.post).toHaveBeenCalledWith(
      "/v1/audio-annotation/transcription-imports",
      expect.objectContaining({
        body: {
          source_kind: "json",
          title: "访谈",
          asset_id: item.id,
          text: "短长",
          segments,
        },
        headers: { "X-FPL-Operation-ID": expect.any(String) },
      }),
    );
    expect(port.created).toHaveBeenCalledWith(result);
    if (version === "1.1")
      expect(original[0]).toHaveProperty("is_overlap", true);
  },
);

it("validates a project source before opening the dialog and never re-uploads that source", async () => {
  const project = {
    kind: "future-props-audio-annotation",
    schema_version: "1.0",
    speakers: [],
    segments: [],
    project: { title: "录音副本" },
  };
  expect(() => parseAudioAnnotationImportFile(project)).toThrow("项目 JSON");
  const imported = parseAudioAnnotationImportFile({
    ...project,
    project: {
      ...project.project,
      source: {
        asset_id: item.id,
        display_name: item.name,
        original_filename: "raw.wav",
      },
    },
  });
  await show("A", true, true, imported);
  expect(title().value).toBe("录音副本");
  expect(host.querySelector('[role="status"]')?.textContent).toContain(
    item.name,
  );
  port.post.mockResolvedValue(result);
  await act(async () => {
    button("导入并打开").click();
  });
  expect(port.post).toHaveBeenCalledTimes(1);
  expect(port.post).toHaveBeenCalledWith(
    "/v1/audio-annotation/imports",
    expect.objectContaining({
      body: {
        title: "录音副本",
        asset_id: item.id,
        schema_version: "1.0",
        speakers: [],
        segments: [],
        custom_emotions: [],
      },
      signal: expect.any(AbortSignal),
    }),
  );
  expect(port.created).toHaveBeenCalledWith(result);
});
