// @vitest-environment jsdom
import { transferableAbortController } from "node:util";
import { AccountAccessProvider } from "@platform/auth/AccountAccess";
import {
  planSpeakerImport,
  mergeImportedSpeakers,
} from "@features/audio-annotation/model";
import { readSpeakerImportFile } from "@features/audio-annotation/speakerImportFile";
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { galgameSpeakerImportSource as source } from "@app/integrations/galgameSpeakerImport";
import { AudioAnnotationSpeakerManager } from "@features/audio-annotation/AudioAnnotationSpeakerManager";
import { audioAnnotationQueryKeys as keys } from "@features/audio-annotation/queryKeys";

// Node needs an absolute base. The real app client, SDK and middleware handle the requests.
vi.hoisted(() => vi.stubEnv("VITE_API_BASE", "https://annotation.test"));
vi.mock("@shared/ui/LoadingState", () => ({
  LoadingState: ({ label }: { label: string }) => <p>{label}</p>,
}));
vi.mock("@fpl/controls", () => ({
  CustomSelect: ({
    value,
    options,
    onChange,
  }: {
    value: string;
    options: { value: string; label: string }[];
    onChange: (value: string) => void;
  }) => (
    <select value={value} onChange={(e) => onChange(e.target.value)}>
      <option value="">请选择</option>
      {options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.label}
        </option>
      ))}
    </select>
  ),
}));

const projects = "/v1/galgame-workshop/projects";
const catalog = {
  items: [
    { id: "a", title: "前篇", status: "active", revision: 3 },
    { id: "b", title: "后篇", status: "active", revision: 8 },
  ],
};
const cast = {
  document: { characters: [{ id: "hero", name: "晓", themeColor: "#abcdef" }] },
};
const expected = [{ id: "hero", name: "晓", color: "#abcdef" }];
const request = vi.fn<(r: Request) => Promise<Response>>();
const onImport = vi.fn(() => 1);
const failed = (status: number) =>
  Response.json({ code: "insufficient_permission" }, { status });
let host: HTMLDivElement;
let root: Root;
let cache: QueryClient;
beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  // Match Node's Request implementation to a Node AbortSignal instead of jsdom's.
  vi.stubGlobal("AbortController", transferableAbortController);
  vi.stubGlobal("fetch", request.mockReset());
  onImport.mockClear();
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
  cache = new QueryClient({
    defaultOptions: { queries: { staleTime: 10_000, retry: false } },
  });
});
afterEach(() => {
  act(() => root.unmount());
  cache.clear();
  host.remove();
  vi.unstubAllGlobals();
});
function render(
  open = true,
  enabled = true,
  projectId = "target",
  owner = "account",
) {
  act(() =>
    root.render(
      <QueryClientProvider client={cache}>
        <AccountAccessProvider userId={owner} permissions={["content.write"]}>
          <AudioAnnotationSpeakerManager
            projectId={projectId}
            open={open}
            importSource={enabled ? source : undefined}
            projectTitle="后篇配音"
            speakers={[]}
            onImport={onImport}
            onChange={vi.fn()}
            onDelete={vi.fn()}
            onClose={vi.fn()}
          />
        </AccountAccessProvider>
      </QueryClientProvider>,
    ),
  );
}
const importButton = () =>
  host.querySelector<HTMLButtonElement>(".annotation-cast-preview button");
async function until(check: () => void) {
  for (let i = 0; i < 50; i++) {
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 10));
    });
    try {
      check();
      return;
    } catch (error) {
      if (i === 49) throw error;
    }
  }
}
function browse() {
  act(() =>
    host.querySelector<HTMLButtonElement>(".annotation-cast-source")!.click(),
  );
}
async function choose() {
  await until(() => expect(host.querySelector("select")).toBeTruthy());
  const select = host.querySelector("select")!;
  expect(select.value).toBe("");
  act(() => {
    select.value = "b";
    select.dispatchEvent(new Event("change", { bubbles: true }));
  });
}
const ready = () => until(() => expect(importButton()?.disabled).toBe(false));

it("uses only the two authenticated GETs and projects the import fields", async () => {
  const characters = Array.from({ length: 9 }, (_, n) => ({
    id: String(n),
    name: String(n),
    expressions: [],
  }));
  request
    .mockResolvedValueOnce(Response.json(catalog))
    .mockResolvedValueOnce(
      Response.json({
        document: { characters: [...characters, ...cast.document.characters] },
      }),
    )
    .mockResolvedValueOnce(Response.json({ document: {} }));
  expect(await source.listProjects()).toEqual(
    catalog.items.map(({ id, title, status }) => ({ id, title, status })),
  );
  const speakers = await source.listSpeakers("a");
  expect(speakers.map((s) => s.color)).toEqual([
    "#E75B55",
    "#4AA3DF",
    "#46B978",
    "#A56DE2",
    "#E59B3D",
    "#D85E9D",
    "#32A6A0",
    "#7586E5",
    "#E75B55",
    "#abcdef",
  ]);
  expect(speakers.at(-1)).toEqual(expected[0]);
  expect(await source.listSpeakers("b")).toEqual([]);
  expect(
    request.mock.calls.map(([r]) => [
      r.method,
      r.credentials,
      new URL(r.url).pathname,
    ]),
  ).toEqual([
    ["GET", "include", projects],
    ["GET", "include", projects + "/a/story"],
    ["GET", "include", projects + "/b/story"],
  ]);
});

it("requires an explicit selection before requesting the story and discards a previous grant when reopened", async () => {
  request
    .mockResolvedValueOnce(Response.json(catalog))
    .mockResolvedValueOnce(Response.json(cast))
    .mockResolvedValueOnce(failed(403));
  render(false);
  render(true, false);
  expect(request).not.toHaveBeenCalled();
  render();
  expect(request).not.toHaveBeenCalled();
  browse();
  await until(() => expect(host.querySelector("select")).toBeTruthy());
  expect(request).toHaveBeenCalledTimes(1);
  await choose();
  await ready();
  expect(request.mock.calls[1][0].url).toContain("/b/story");
  act(() => importButton()!.click());
  expect(onImport).toHaveBeenCalledWith(expected);
  render(false);
  render();
  browse();
  await until(() => expect(host.querySelector('[role="alert"]')).toBeTruthy());
  expect(importButton()).toBeNull();
  expect(request).toHaveBeenCalledTimes(3);
});

it("distinguishes a missing route from a successful empty list", async () => {
  request
    .mockResolvedValueOnce(failed(404))
    .mockResolvedValueOnce(Response.json({ items: [] }));
  render();
  browse();
  await until(() => expect(host.querySelector('[role="alert"]')).toBeTruthy());
  expect(host.textContent).not.toContain("暂无可导入");
  render(false);
  render();
  browse();
  await until(() => expect(host.textContent).toContain("暂无可导入"));
  expect(host.querySelector('[role="alert"]')).toBeNull();
});

it("blocks cached roles while refreshing and after a denial", async () => {
  const pending = Promise.withResolvers<Response>();
  request
    .mockResolvedValueOnce(Response.json(catalog))
    .mockResolvedValueOnce(Response.json(cast))
    .mockReturnValueOnce(pending.promise);
  render();
  browse();
  await choose();
  await ready();
  void cache.invalidateQueries({ queryKey: keys.speakerImportStory("b") });
  await until(() => expect(importButton()).toBeNull());
  pending.resolve(failed(403));
  await until(() => expect(host.querySelector('[role="alert"]')).toBeTruthy());
  act(() => importButton()?.click());
  expect(onImport).not.toHaveBeenCalled();
});

it("invalidates a removed selection and does not import the old project's characters", async () => {
  request
    .mockResolvedValueOnce(Response.json(catalog))
    .mockResolvedValueOnce(Response.json(cast))
    .mockResolvedValueOnce(Response.json({ items: [catalog.items[0]] }));
  render();
  browse();
  await choose();
  await ready();
  await act(async () => {
    await cache.invalidateQueries({ queryKey: keys.speakerImportProjects });
  });
  await until(() =>
    expect(host.querySelector("select")?.options).toHaveLength(2),
  );
  act(() => importButton()?.click());
  expect(onImport).not.toHaveBeenCalled();
  expect(request).toHaveBeenCalledTimes(3);
});

it("aborts pending roles on selection change and close, ignoring late results", async () => {
  const old = Promise.withResolvers<Response>();
  request
    .mockResolvedValueOnce(Response.json(catalog))
    .mockReturnValueOnce(old.promise)
    .mockReturnValueOnce(new Promise(() => {}));
  render();
  browse();
  await choose();
  await until(() => expect(request).toHaveBeenCalledTimes(2));
  const select = host.querySelector("select")!;
  act(() => {
    select.value = "a";
    select.dispatchEvent(new Event("change", { bubbles: true }));
  });
  await until(() => expect(request).toHaveBeenCalledTimes(3));
  expect(request.mock.calls[1][0].signal.aborted).toBe(true);
  await act(async () => old.resolve(Response.json(cast)));
  expect(importButton()).toBeNull();
  render(false);
  expect(request.mock.calls[2][0].signal.aborted).toBe(true);
});

it("cancels the project GET if the dialog closes before it settles", async () => {
  request.mockReturnValueOnce(new Promise(() => {}));
  render();
  browse();
  await until(() => expect(request).toHaveBeenCalledTimes(1));
  render(false);
  expect(request.mock.calls[0][0].signal.aborted).toBe(true);
});

it("blocks a stale click before React renders a project recheck", async () => {
  request
    .mockResolvedValueOnce(Response.json(catalog))
    .mockResolvedValueOnce(Response.json(cast))
    .mockResolvedValueOnce(failed(403));
  render();
  browse();
  await choose();
  await ready();
  act(() => {
    void cache.invalidateQueries({ queryKey: keys.speakerImportProjects });
    importButton()!.click();
  });
  await until(() => expect(host.querySelector('[role="alert"]')).toBeTruthy());
  expect(onImport).not.toHaveBeenCalled();
  expect(importButton()).toBeNull();
});

const entry = { name: "林夏", color: "#E75B55" };
const sample = {
  format: "fpl.galgame-speakers",
  version: 1,
  characters: [entry],
};
const encode = (value: unknown) =>
  new TextEncoder().encode(JSON.stringify(value)).buffer;
function roster(value: unknown = sample, read?: () => Promise<ArrayBuffer>) {
  const bytes = encode(value);
  return {
    name: "galgame-speakers.json",
    size: bytes.byteLength,
    arrayBuffer: read ?? (async () => bytes),
  } as File;
}
function pick(file: File) {
  const input = host.querySelector<HTMLInputElement>("input[type=file]")!;
  Object.defineProperty(input, "files", { value: [file], configurable: true });
  act(() => input.dispatchEvent(new Event("change", { bubbles: true })));
}
it("previews a local file without network access or edits and confirms exactly once", async () => {
  render();
  expect(host.textContent).toContain("选择角色名单");
  pick(roster());
  await ready();
  expect(host.textContent).toContain("林夏");
  expect(onImport).not.toHaveBeenCalled();
  const button = importButton()!;
  act(() => {
    button.click();
    button.click();
  });
  expect(onImport).toHaveBeenCalledTimes(1);
  expect(onImport).toHaveBeenCalledWith([{ ...entry, id: "" }]);
  expect(request).not.toHaveBeenCalled();
  expect(host.textContent).toContain("已加入 1");
});
it("rejects invalid and oversized lists without keeping an earlier preview or contacting a service", async () => {
  render();
  pick(roster());
  await ready();
  const read = vi.fn();
  const oversized = { ...roster(), size: 1024 * 1024 + 1, arrayBuffer: read };
  pick(oversized);
  await until(() => expect(host.textContent).toContain("超过 1 MiB"));
  expect(read).not.toHaveBeenCalled();
  expect(importButton()).toBeNull();
  expect(host.textContent).not.toContain("林夏");
  pick(roster({ ...sample, characters: [] }));
  await until(() => expect(host.textContent).toContain("没有角色"));
  expect(onImport).not.toHaveBeenCalled();
  expect(request).not.toHaveBeenCalled();
});
it.each([
  { ...sample, format: "another" },
  { ...sample, version: 2 },
  { ...sample, characters: new Array(201).fill(entry) },
  { ...sample, extra: "unrelated" },
  { ...sample, characters: [{ ...entry, id: "foreign" }] },
  { ...sample, characters: [{ ...entry, name: "   " }] },
  { ...sample, characters: [{ ...entry, name: "\ud800" }] },
  { ...sample, characters: [{ ...entry, name: "声".repeat(121) }] },
  { ...sample, characters: [{ ...entry, color: "red" }] },
  { ...sample, characters: [entry, null] },
])("rejects invalid file structure (%#)", async (value) => {
  await expect(readSpeakerImportFile(roster(value))).rejects.toThrow();
});
it("rejects malformed UTF-8 even inside a string", async () => {
  const bytes = new Uint8Array(encode(sample));
  bytes[bytes.findIndex((byte) => byte >= 128)] = 255;
  await expect(
    readSpeakerImportFile(roster(sample, async () => bytes.buffer)),
  ).rejects.toThrow("UTF-8");
});
it.each(["project", "account", "close", "other file", "other source"])(
  "discards a delayed read after changing %s",
  async (mode) => {
    const old = Promise.withResolvers<ArrayBuffer>();
    render();
    pick(roster(sample, () => old.promise));
    if (mode === "project") render(true, true, "new");
    if (mode === "account") render(true, true, "target", "other");
    if (mode === "close") {
      render(false);
      render();
    }
    if (mode === "other file") {
      pick(roster({ ...sample, characters: [{ ...entry, name: "星野" }] }));
      await ready();
    }
    if (mode === "other source") {
      request.mockResolvedValueOnce(Response.json({ items: [] }));
      browse();
      await until(() => expect(host.textContent).toContain("暂无可导入"));
    }
    await act(async () => old.resolve(encode(sample)));
    expect(host.textContent).not.toContain("林夏");
    if (mode === "other file") expect(host.textContent).toContain("星野");
    else expect(importButton()).toBeNull();
    expect(onImport).not.toHaveBeenCalled();
    expect(request).toHaveBeenCalledTimes(mode === "other source" ? 1 : 0);
  },
);
it("deduplicates before applying capacity and preserves the first color and independent local IDs", async () => {
  const speakers = Array.from({ length: 62 }, (_, i) => ({
    ...entry,
    id: String(i),
    name: "已有" + i,
  }));
  const names = [
    "已有1",
    "Straße",
    "STRASSE",
    "😀".repeat(81),
    "😀".repeat(80),
    "第三人",
    "第三人",
  ];
  const rows = await readSpeakerImportFile(
    roster({
      ...sample,
      characters: names.map((name, i) => ({
        name,
        color: i === 1 ? "#123456" : "#789abc",
      })),
    }),
  );
  const plan = planSpeakerImport(speakers, rows);
  expect(plan).toMatchObject({ duplicate: 3, invalid: 1, overflow: 1 });
  let id = 0;
  const result = mergeImportedSpeakers(speakers, rows, () => "local-" + ++id);
  expect(result).toHaveLength(64);
  expect(result.slice(62)).toEqual([
    { name: "Straße", color: "#123456", id: "local-1" },
    { name: "😀".repeat(80), color: "#789abc", id: "local-2" },
  ]);
});
it("shows the same skip reasons and limits for authorized stories and local files", async () => {
  const characters = [
    entry,
    { ...entry, name: " 林夏 " },
    { ...entry, name: "声".repeat(81) },
    ...Array.from({ length: 64 }, (_, i) => ({ ...entry, name: "演员" + i })),
  ];
  render();
  pick(roster({ ...sample, characters }));
  await ready();
  const summary = host.querySelector(".annotation-cast-preview p")!.textContent;
  expect(summary).toContain("待加入 64 人");
  expect(summary).toContain("重名 1 个");
  expect(summary).toContain("超过 80 字 1 个");
  expect(summary).toContain("超出 64 人上限 1 个");
  request
    .mockResolvedValueOnce(Response.json(catalog))
    .mockResolvedValueOnce(
      Response.json({
        document: {
          characters: characters.map((c, i) => ({
            name: c.name,
            id: "id" + i,
            themeColor: c.color,
          })),
        },
      }),
    );
  browse();
  await choose();
  await ready();
  expect(host.querySelector(".annotation-cast-preview p")!.textContent).toBe(
    summary,
  );
  expect(onImport).not.toHaveBeenCalled();
  act(() => importButton()!.click());
  expect(onImport.mock.calls[0][0]).toHaveLength(64);
});
