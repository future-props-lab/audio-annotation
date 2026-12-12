// @vitest-environment jsdom
import { act, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { it, expect, vi } from "vitest";
import AnnotationApplication from "@app/entries/AnnotationApplication";
import { AccountAccessProvider } from "@platform/auth/AccountAccess";

const pending = vi.hoisted(() => Promise.withResolvers<void>());
vi.mock("@app/StudioAuthGate", () => ({
  useStudioSession: () => ({ me: { user: { id: "demo" } } }),
}));
vi.mock("@features/amadeus/PageProvider", () => ({
  AmadeusPageProvider: ({ children }: { children: ReactNode }) => children,
}));
vi.mock("@app/entries/ApplicationUpdate", () => ({
  ApplicationUpdate: () => null,
}));
vi.mock("@app/layout/StudioGlobalHeader", () => ({
  WorkshopUtilities: () => null,
}));
vi.mock("@shared/ui/LoadingState", () => ({
  LoadingState: ({ label }: { label: string }) => <span>{label}</span>,
}));
vi.mock("@app/integrations/galgameSpeakerImport", () => ({
  galgameSpeakerImportSource: undefined,
}));
vi.mock("@features/audio-annotation/AudioAnnotationProjectsPage", async () => {
  await pending.promise;
  return {
    AudioAnnotationProjectsPage: ({
      onOpen,
    }: {
      onOpen: (id: string) => void;
    }) => <button onClick={() => onOpen("a/b")}>开始标注</button>,
  };
});
vi.mock("@features/audio-annotation/AudioAnnotationEditorPage", () => ({
  AudioAnnotationEditorPage: ({
    accountId,
    projectId,
    onBack,
  }: {
    accountId: string;
    projectId: string;
    onBack: () => void;
  }) => (
    <button onClick={onBack}>
      {accountId} {projectId}
    </button>
  ),
}));

it("retains the collapsed branded sidebar while loading the list and reopens it after the full-screen editor", async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("matchMedia", () => ({
    matches: false,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  }));
  const previous = location.href,
    state = history.state;
  const key = "future-props-sidebar-audio-annotation-collapsed";
  history.replaceState(null, "", "/apps/audio-annotation");
  const host = document.createElement("div");
  const root = createRoot(host);
  try {
    await act(async () =>
      root.render(
        <AccountAccessProvider userId="demo" permissions={["content.write"]}>
          <AnnotationApplication />
        </AccountAccessProvider>,
      ),
    );
    expect(host.querySelector(".workshop-main")?.textContent).toContain(
      "正在打开页面",
    );
    const toggle = host.querySelector<HTMLButtonElement>(
      ".responsive-desktop-toggle",
    )!;
    act(() => toggle.click());
    expect(localStorage.getItem(key)).toBe("true");
    expect(
      host.querySelector<HTMLImageElement>(".workshop-brand img")?.srcset,
    ).toContain("/brand/thumbnails/audio-annotation-mark");
    await act(async () => pending.resolve());
    expect(host.querySelector(".responsive-desktop-toggle")).toBe(toggle);
    await act(async () =>
      host.querySelector<HTMLButtonElement>(".workshop-main button")!.click(),
    );
    expect(location.pathname).toBe("/apps/audio-annotation/projects/a%2Fb");
    expect(host.querySelector(".workshop-shell")).toBeNull();
    expect(host.textContent).toBe("demo a/b");
    await act(async () => host.querySelector("button")!.click());
    expect(location.pathname).toBe("/apps/audio-annotation");
    expect(
      host.querySelector(".responsive-sidebar-track.is-collapsed"),
    ).not.toBeNull();
  } finally {
    act(() => root.unmount());
    history.replaceState(state, "", previous);
    localStorage.removeItem(key);
    vi.unstubAllGlobals();
  }
});
