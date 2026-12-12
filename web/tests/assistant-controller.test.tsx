// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { beforeEach, afterEach, expect, it, vi } from "vitest";
import {
  AmadeusPageContext,
  createPageBridge,
} from "@features/amadeus/PageContext";
import { useAmadeusController } from "@features/amadeus/useAmadeusController";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { AmadeusWindow } from "@features/amadeus/Window";
import type { AccountSessionContext } from "@features/accounts";

const io = vi.hoisted(() => ({ read: vi.fn(), request: vi.fn() }));
vi.mock("@features/amadeus/Avatar", () => ({ AmadeusAvatar: () => null }));
vi.mock("@features/amadeus/ProjectPicker", () => ({
  ProjectPicker: () => null,
}));
vi.mock("@platform/api/client", () => ({
  fetchApiBlob: vi.fn(),
  api: { GET: async () => ({ local_browser: false }) },
  unwrap: (value: unknown) => value,
  fetchApiJson: io.read,
  requestApi: io.request,
  ApiError: Error,
}));
vi.mock("@features/code-agents", () => ({
  getAgents: async () => ({
    items: [{ id: "codex", available: true, model_catalog: "preset" }],
  }),
}));
vi.mock("@features/applications", () => ({ APPLICATION_DEFINITIONS: [] }));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root;
let cache: QueryClient;
let host: HTMLDivElement;
let controller: ReturnType<typeof useAmadeusController>;
function Host({ owner }: { owner: string }) {
  controller = useAmadeusController(owner);
  return null;
}
async function show(owner: string) {
  const bridge = createPageBridge(owner, () => {});
  await act(async () =>
    root.render(
      <AmadeusPageContext.Provider value={bridge}>
        <Host owner={owner} key={owner} />
      </AmadeusPageContext.Provider>,
    ),
  );
  expect(controller.detail?.conversation.id).toBe("c");
}
beforeEach(() => {
  host = document.createElement("div");
  cache = new QueryClient();
  root = createRoot(host);
  io.request.mockReset();
  io.read.mockReset().mockImplementation(async (path: string) => {
    const conversation = {
      id: "c",
      title: "conversation",
      agent_id: "codex",
      revision: 1,
    };
    if (path.endsWith("/runs/active")) return null;
    if (path.endsWith("/runs")) return [];
    if (path.endsWith("/conversations")) return { items: [conversation] };
    if (path.endsWith("/c"))
      return {
        conversation,
        messages: [],
        actions: [
          {
            id: "script",
            tool_name: "run_script",
            arguments: {},
            arguments_sha256: "hash",
            run_id: "r",
            status: io.request.mock.calls.length ? "unknown" : "pending",
          },
        ],
      };
    return { items: [] };
  });
});
afterEach(async () => {
  await act(async () => root.unmount());
  cache.clear();
  sessionStorage.clear();
  localStorage.clear();
});

it("retains script output and reconciles an unknown receipt without resubmission", async () => {
  await show("A");
  io.request.mockResolvedValue(
    new Response(
      '{"type":"output","text":"local output"}\n{"type":"end","action":{"id":"script","status":"unknown"}}\n',
    ),
  );
  await act(async () => {
    await controller.decideApproval("script", true);
  });
  expect(io.request).toHaveBeenCalledTimes(1);
  expect(io.request).toHaveBeenCalledWith(
    "/v1/amadeus/conversations/c/actions/script/execute/stream",
    { method: "POST" },
  );
  expect(controller.scriptOutput).toBe("local output");
  expect(controller.error).toContain("不会自动重试");
  expect(
    io.read.mock.calls.filter(([, init]) => init?.method === "POST"),
  ).toHaveLength(1);
  await show("B");
  expect(controller.scriptOutput).toBe("");
});

it("never starts an approved script after the account changes while waiting for the decision", async () => {
  await show("A");
  const approval = Promise.withResolvers<void>();
  io.read.mockImplementationOnce(() => approval.promise);
  let pending: Promise<void>;
  await act(async () => {
    pending = controller.decideApproval("script", true);
  });
  expect(io.read).toHaveBeenLastCalledWith(
    "/v1/amadeus/conversations/c/actions/script/decision",
    expect.objectContaining({ method: "POST" }),
  );
  await show("B");
  await act(async () => {
    approval.resolve();
    await pending;
  });
  expect(io.request).not.toHaveBeenCalled();
  expect(controller.scriptOutput).toBe("");
});

it("wires the shared approval card to one host script and replaces it with the unknown receipt", async () => {
  const session = {
    me: { user: { id: "A" }, permission_keys: ["content.write"] },
  } as AccountSessionContext;
  const bridge = createPageBridge("A", () => {});
  io.request.mockResolvedValue(
    new Response(
      '{"type":"end","action":{"id":"script","status":"unknown"}}\n',
    ),
  );
  await act(async () =>
    root.render(
      <QueryClientProvider client={cache}>
        <AmadeusPageContext.Provider value={bridge}>
          <AmadeusWindow session={session} />
        </AmadeusPageContext.Provider>
      </QueryClientProvider>,
    ),
  );
  const approve = () =>
    Array.from(host.querySelectorAll("button")).find(
      (button) => button.textContent === "批准并执行",
    );
  expect(host.textContent).toContain("待批准 · 未执行");
  await act(async () => {
    approve()!.click();
    approve()!.click();
  });
  expect(io.request).toHaveBeenCalledTimes(1);
  expect(
    io.read.mock.calls
      .filter(([, init]) => init?.method === "POST")
      .map(([path]) => path),
  ).toEqual(["/v1/amadeus/conversations/c/actions/script/decision"]);
  expect(host.textContent).toContain("结果待核实");
  expect(host.querySelector('[role="alert"]')?.textContent).toContain(
    "不会自动重试",
  );
  expect(approve()).toBeUndefined();
});

it("keeps script output scoped to the originating conversation without exposing cancellation", async () => {
  await show("A");
  io.request.mockResolvedValueOnce(
    new Response(
      '{"type":"output","text":"only C"}\n{"type":"end","action":{"id":"script","status":"unknown"}}\n',
    ),
  );
  await act(async () => {
    await controller.decideApproval("script", true);
  });
  expect(controller.scriptOutput).toBe("only C");
  expect(controller).not.toHaveProperty("cancelApproval");
  expect(controller).not.toHaveProperty("actionExecution");
  io.read.mockImplementationOnce(async () => ({
    conversation: { id: "d", title: "D", revision: 1 },
    messages: [],
    actions: [{ id: "script", status: "pending", tool_name: "run_script" }],
  }));
  await act(async () => {
    await controller.open("d");
  });
  expect(controller.detail?.conversation.id).toBe("d");
  expect(controller.scriptOutput).toBe("");
});

it("uses the text-only limit even when the server calls the file an image", async () => {
  await show("A");
  const item = {
    name: "note.png",
    kind: "import",
    bytes: 1024 * 1024 + 1,
    sha256: "",
  };
  await act(async () => {
    await controller.previewFile(item);
  });
  expect(controller.error).toContain("1 MiB");
  expect(io.request).not.toHaveBeenCalled();
  io.request.mockResolvedValueOnce(
    new Response("notes", { headers: { "Content-Type": "image/png" } }),
  );
  await act(async () => {
    await controller.previewFile({ ...item, bytes: 5 });
  });
  expect(controller.filePreview, controller.error).toEqual({
    conversationId: "c",
    name: "note.png",
    text: "notes",
  });
});

it("ignores retained file controls even after returning to the same conversation", async () => {
  await show("A");
  const old = controller;
  io.read.mockImplementationOnce(async () => ({
    conversation: { id: "d", title: "D", revision: 1 },
    messages: [],
    actions: [],
  }));
  await act(async () => {
    await controller.open("d");
  });
  await act(async () => {
    await controller.open("c");
  });
  expect(controller.detail?.conversation.id).toBe("c");
  const item = { name: "note.txt", kind: "import", bytes: 5, sha256: "" };
  await act(async () => {
    await old.showFiles();
    await old.previewFile(item);
    await old.downloadFile(item);
  });
  expect(io.request).not.toHaveBeenCalled();
  expect(controller.filesOpen).toBe(false);
  expect(controller.error).toBe("");
});
