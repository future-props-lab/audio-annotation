// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { beforeEach, afterEach, expect, it, vi } from "vitest";
import { AmadeusPageContext } from "@features/amadeus/PageContext";
import { createPageBridge } from "@features/amadeus/pageBridge";
import { useAmadeusController } from "@features/amadeus/useAmadeusController";

const io = vi.hoisted(() => ({ read: vi.fn(), request: vi.fn() }));
vi.mock("@platform/api/client", () => ({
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
  root = createRoot(document.createElement("div"));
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
