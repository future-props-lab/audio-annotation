import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "node:http";
import { mkdtemp, mkdir, writeFile, chmod, rm } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import { apply } from "../src/index.mjs";
import { applicationRequest } from "../src/client.mjs";

const root = fileURLToPath(new URL("../", import.meta.url));
test("registers only a ready owned service, calls declared tools, and supports explicit connection-only mode on unload", async () => {
  await mkdir(root + ".local", { recursive: true });
  const temporary = await mkdtemp(root + ".local/plugin-");
  const applications = new Map();
  let active = 0;
  const cleanups = [];
  const server = createServer((request, response) => {
    response.setHeader("Content-Type", "application/json");
    if (request.url === "/ready")
      return response.end(
        JSON.stringify({
          status: "ready",
          application: "dsh-audio-annotation",
        }),
      );
    if (request.headers.authorization !== "Bearer isolated-plugin-token") {
      response.writeHead(403).end("{}");
      return;
    }
    if (request.url === "/v1/audio-annotation/projects")
      return response.end(
        JSON.stringify({ items: [{ id: "project-1", title: "独立项目" }] }),
      );
    if (request.url === "/v1/audio-annotation/projects/project-1/snapshot") {
      response.setHeader("Content-Type", "application/zip");
      return response.end(Buffer.from("isolated-export"));
    }
    response.writeHead(404).end("{}");
  });
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  const endpoint = "http://127.0.0.1:" + server.address().port;
  const file = temporary + "/plugin.json";
  await writeFile(
    file,
    JSON.stringify({ endpoint, token: "isolated-plugin-token" }),
    { mode: 0o600 },
  );
  const ctx = {
    inject() { return { dispose() {} }; },
    effect(fn) {
      const dispose = fn();
      if (dispose) cleanups.push(dispose);
    },
    dshCore: {
      registerApplication(app) {
        assert.equal(
          active,
          0,
          "registration must be replaced, not duplicated",
        );
        active++;
        applications.set(app.id, app);
        return () => {
          active--;
          applications.delete(app.id);
        };
      },
      async importResource(data, metadata) {
        assert.equal(Buffer.from(data).toString(), "isolated-export");
        return { id: "core-resource", ...metadata };
      },
    },
  };
  try {
    for await (const dispose of apply(ctx, {
      endpoint,
      credentialFile: file,
      manageService: false,
    }))
      cleanups.push(dispose);
    for (
      let i = 0;
      i < 100 && !applications.get("audio-annotation")?.dashboard.url;
      i++
    )
      await new Promise((r) => setTimeout(r, 10));
    const app = applications.get("audio-annotation");
    assert.equal(app.dashboard.url, endpoint + "/apps/audio-annotation");
    const context = {
      signal: new AbortController().signal,
      sessionId: "isolated",
    };
    const projects = await app.tools
      .find((tool) => tool.name === "list_projects")
      .execute({}, context);
    assert.equal(projects.items[0].id, "project-1");
    const operations = await app.tools
      .find((tool) => tool.name === "list_operations")
      .execute({}, context);
    assert.ok(
      operations.some((op) => op.path === "/v1/audio-annotation/projects"),
    );
    const list = operations.find(
      (op) =>
        op.method === "GET" && op.path === "/v1/audio-annotation/projects",
    );
    const result = await app.tools
      .find((tool) => tool.name === "request")
      .execute({ operation_id: list.operation_id }, context);
    assert.equal(result.items.length, 1);
    const exported = await applicationRequest(
      ctx,
      { credentialFile: file },
      new URL(endpoint),
      "audio-annotation",
      {
        method: "GET",
        path: "/v1/audio-annotation/projects/{project_id}/snapshot",
      },
      { path: { project_id: "project-1" } },
      context,
    );
    assert.equal(exported.resource.id, "core-resource");
    await chmod(file, 0o644);
    await assert.rejects(
      () => app.tools[0].execute({}, context),
      /仅所有者可读/,
    );
    for (const dispose of cleanups.splice(0).reverse()) await dispose();
    assert.equal(applications.size, 0);
    assert.equal((await fetch(endpoint + "/ready")).status, 200);
  } finally {
    for (const dispose of cleanups.splice(0).reverse()) await dispose();
    await new Promise((resolve) => server.close(resolve));
    await rm(temporary, { recursive: true });
  }
});
test("rejects nonlocal addresses and URLs carrying credentials", () => {
  for (const endpoint of [
    "https://example.com",
    "http://user:pass@127.0.0.1:9360",
    "http://127.0.0.1:9360/?token=x",
  ])
    assert.throws(() => apply({}, { endpoint }), /本机独立服务地址/);
});

test("managed applications start on demand and survive plugin detachment", async () => {
  const events = [], cleanups = [];
  let registered;
  const ctx = {
    inject() { return { dispose() {} }; },
    dshCore: {
      manageLocalService(options) {
        assert.equal(options.id, "dsh-audio-annotation");
        assert.equal(options.nativeGo.executable, "/isolated/app");
        return {
          async start() { events.push("start"); throw new Error("isolated start failure"); },
          async stop() { events.push("stop"); },
          dispose() { events.push("detach"); },
        };
      },
      registerApplication(app) {
        events.push("register"); registered = app;
        return () => events.push("unregister");
      },
    },
  };
  try {
    for await (const dispose of apply(ctx, {
      endpoint: "http://127.0.0.1:9", manageService: true,
      goExecutable: "/isolated/app", goDataRoot: "/isolated/data",
    })) cleanups.push(dispose);
    assert.deepEqual(events, ["register"]);
    await assert.rejects(() => registered.tools.find(t => t.name === "list_projects").execute({}, {}), /isolated start failure/);
    assert.equal(events.at(-1), "start");
  } finally {
    for (const dispose of cleanups.reverse()) await dispose();
  }
  assert.ok(events.includes("unregister"));
  assert.equal(events.at(-1), "detach");
  assert.ok(!events.includes("stop"));
});
