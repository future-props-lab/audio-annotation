// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { beforeEach, afterEach, expect, it, vi } from "vitest";
import { AmadeusPageContext } from "@features/amadeus/PageContext";
import { createPageBridge } from "@features/amadeus/pageBridge";
import { useAmadeusController } from "@features/amadeus/useAmadeusController";
import { AmadeusWindow } from "@features/amadeus/Window";
import type { AccountSessionContext } from "@features/accounts";

const io = vi.hoisted(() => ({ read: vi.fn(), request: vi.fn() }));
vi.mock("@features/accounts", () => ({ useRuntimeAccess: () => false }));
vi.mock("@features/amadeus/Avatar", () => ({ AmadeusAvatar: () => null }));
vi.mock("@features/amadeus/ProjectPicker", () => ({
  ProjectPicker: () => null,
}));
vi.mock("@platform/api/client", () => ({
  fetchApiBlob: vi.fn(),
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
  sessionStorage.clear();
  localStorage.clear();
});

it("retains script output and reconciles an unknown receipt without resubmission", async () => {
  await show("A");
  io.request.mockResolvedValue(
    new Response(
      '{"type":"output","text":"local output"}\n{"type":"end","action":{"status":"unknown"}}\n',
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
    new Response('{"type":"end","action":{"status":"unknown"}}\n'),
  );
  await act(async () =>
    root.render(
      <AmadeusPageContext.Provider value={bridge}>
        <AmadeusWindow session={session} />
      </AmadeusPageContext.Provider>,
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
