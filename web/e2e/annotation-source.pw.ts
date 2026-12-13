// From web/ run node_modules/.bin/playwright test -c e2e/playwright.config.ts
import { expect, test } from "@playwright/test";
import { createServer, type ViteDevServer } from "vite";
import { fileURLToPath } from "node:url";

let server: ViteDevServer;
test.beforeAll(async () => {
  server = await createServer({
    root: fileURLToPath(new URL("../", import.meta.url)),
    server: { host: "127.0.0.1", strictPort: false, port: 0, hmr: false },
    optimizeDeps: { entries: ["index.html"] },
  });
  await server.listen();
});
test.afterAll(async () => server?.close());

function silence() {
  const wav = Buffer.alloc(16044);
  wav.write("RIFF");
  wav.writeUInt32LE(wav.length - 8, 4);
  wav.write("WAVEfmt ", 8);
  wav.writeUInt32LE(16, 16);
  wav.writeUInt16LE(1, 20);
  wav.writeUInt16LE(1, 22);
  wav.writeUInt32LE(8000, 24);
  wav.writeUInt32LE(16000, 28);
  wav.writeUInt16LE(2, 32);
  wav.writeUInt16LE(16, 34);
  wav.write("data", 36);
  wav.writeUInt32LE(wav.length - 44, 40);
  return wav;
}

for (const width of [1280, 390]) {
  test(
    "retries a source upload separately from a project write at " + width,
    async ({ page }) => {
      await page.setViewportSize({ width, height: 840 });
      const app = new URL(
        "apps/audio-annotation",
        server.resolvedUrls!.local[0],
      );
      const uploads: string[] = [],
        projects: string[] = [],
        unexpected: string[] = [];
      const recording = silence();
      const fileName = width === 390 ? "A".repeat(160) + ".wav" : "原声.wav";
      page.on("pageerror", (err) => unexpected.push(err.message));
      await page
        .context()
        .addCookies([
          {
            name: "dsh_audio_annotation_csrf",
            value: "fixture",
            url: app.origin,
          },
        ]);
      await page.route("**/*", async (route) => {
        const request = route.request(),
          url = new URL(request.url()),
          path = url.pathname;
        if (url.origin !== app.origin) {
          unexpected.push(url.origin);
          return route.abort();
        }
        if (path === "/ready")
          return route.fulfill({
            json: { application: "dsh-audio-annotation" },
          });
        if (!path.startsWith("/v1/")) return route.continue();
        if (path === "/v1/auth/me")
          return route.fulfill({
            json: {
              user: { id: "fixture" },
              permission_keys: ["content.read", "content.write"],
            },
          });
        if (request.method() === "POST") {
          const headers = request.headers(),
            operation = headers["x-fpl-operation-id"];
          expect(headers["x-csrf-token"]).toBe("fixture");
          expect(operation).toMatch(/^[0-9a-f-]{36}$/);
          if (path === "/v1/files") {
            uploads.push(operation);
            expect(request.postDataBuffer()?.includes(recording)).toBe(true);
            return uploads.length === 1
              ? route.fulfill({ status: 503, json: { detail: "delayed" } })
              : route.fulfill({
                  json: { id: "asset", display_name: fileName },
                });
          }
          if (path === "/v1/audio-annotation/projects") {
            projects.push(operation);
            expect(request.postDataJSON()).toEqual({
              title: "录音实验",
              asset_id: "asset",
            });
            return projects.length === 1
              ? route.fulfill({ status: 503, json: { detail: "delayed" } })
              : route.fulfill({ json: { id: "created", asset_id: "asset" } });
          }
          unexpected.push(path);
        }
        if (
          path === "/v1/automation/runtime" ||
          (path === "/v1/files" && url.searchParams.has("media_kind"))
        )
          unexpected.push(request.url());
        if (path.startsWith("/v1/audio-annotation/projects/created"))
          return route.fulfill({
            status: 404,
            json: { detail: "fixture ends on navigation" },
          });
        return route.fulfill({
          json: { items: [], folders: [], breadcrumbs: [] },
        });
      });
      await page.goto(app.href);
      await page.getByRole("button", { name: "新建任务", exact: true }).click();
      const dialog = page.getByRole("dialog", { name: "新建标注任务" });
      await dialog.getByLabel("任务名称").fill("录音实验");
      await dialog
        .getByLabel("上传录音文件")
        .setInputFiles({
          name: fileName,
          mimeType: "audio/wav",
          buffer: recording,
        });
      const submit = dialog.getByRole("button", { name: "创建并打开" });
      await expect(dialog.getByRole("alert")).toContainText("上传结果未确认");
      await expect(submit).toBeDisabled();
      expect(uploads).toHaveLength(1);
      await dialog.getByRole("button", { name: "重试上传" }).click();
      const summary = dialog.getByText("已选录音 " + fileName);
      await expect(summary).toBeVisible();
      await expect(dialog.getByLabel("任务名称")).toHaveValue("录音实验");
      await submit.click();
      const warning = dialog.getByRole("alert");
      await expect(warning).toContainText("创建结果未确认");
      const recordingBox = await summary.boundingBox();
      const warningBox = await warning.boundingBox();
      expect(
        warningBox!.y - recordingBox!.y - recordingBox!.height,
      ).toBeGreaterThanOrEqual(8);
      expect(uploads).toEqual([uploads[0], uploads[0]]);
      expect(projects).toHaveLength(1);
      expect(uploads[0]).not.toBe(projects[0]);
      expect(
        await dialog.evaluate((node) => node.scrollWidth - node.clientWidth),
      ).toBeLessThanOrEqual(1);
      await submit.click();
      await expect(page).toHaveURL(
        /\/apps\/audio-annotation\/projects\/created$/,
      );
      expect(projects).toEqual([projects[0], projects[0]]);
      expect(uploads).toHaveLength(2);
      expect(unexpected).toEqual([]);
    },
  );
}
