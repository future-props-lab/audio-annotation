/** DSH lifecycle adapter. The independent application owns its own process and data. */
import Schema from "@deepseek-ai/schemastery";
import { readFileSync } from "node:fs";
import { applicationRequest } from "./client.mjs";
const operations = JSON.parse(
  readFileSync(new URL("./operations.json", import.meta.url), "utf8"),
);
const schemas = JSON.parse(
  readFileSync(new URL("./schemas.json", import.meta.url), "utf8"),
);
function describe(operation) {
  const selected = {},
    pending = [operation.operation];
  while (pending.length) {
    const value = pending.pop();
    if (Array.isArray(value)) {
      pending.push(...value);
      continue;
    }
    if (!value || typeof value !== "object") continue;
    const name = value.$ref?.split("/").at(-1);
    if (name && schemas[name] && !selected[name]) {
      selected[name] = schemas[name];
      pending.push(schemas[name]);
    }
    pending.push(
      ...Object.values(value).filter((v) => v && typeof v === "object"),
    );
  }
  return { operation: operation.operation, schemas: selected };
}
const nativeTools = JSON.parse(readFileSync(new URL("./native-tools.json", import.meta.url), "utf8"));
export const inject = ["dshCore"];
export const name = "dsh-audio-annotation";
export const Config = Schema.object({
  manageService: Schema.boolean()
    .default(false)
    .description("按业务请求启动本应用；停用插件只解绑"),
  goExecutable: Schema.string().description('明确选择已安装的 Go 工坊可执行文件'),
  goDataRoot: Schema.string().description('对应的既有 Go 数据根；启动不初始化或迁入'),
  goEnvironment: Schema.dict(Schema.string()).description('明确声明的私有引擎路径'),
  goWebRoot: Schema.string().description('Go 页面构建目录'),
  endpoint: Schema.string()
    .default("http://127.0.0.1:9366")
    .description("独立工坊服务地址"),
  credentialFile: Schema.string().description(
    "应用初始化生成的 plugin.json 路径",
  ),
});
export const apply = (ctx, config = {}) => {
  const endpoint = new URL(config.endpoint || "http://127.0.0.1:9366");
  if (
    endpoint.protocol !== "http:" ||
    endpoint.hostname !== "127.0.0.1" ||
    endpoint.username ||
    endpoint.password ||
    endpoint.search ||
    endpoint.hash ||
    endpoint.pathname !== "/"
  )
    throw new Error("应用连接必须是本机独立服务地址。");
  return (async function* () {
    const service = ctx.dshCore.manageLocalService?.({
            id: "dsh-audio-annotation",
            endpoint: endpoint.href,
            nativeGo: config.goExecutable || config.goDataRoot || config.goWebRoot ? {
              executable:config.goExecutable || '', dataRoot:config.goDataRoot || '', webRoot:config.goWebRoot, environment:config.goEnvironment,
            } : undefined,
            manageService: config.manageService,
            manifest: new URL("./runtime/service.json", import.meta.url),
          });
    if (config.manageService === true && !service)
      throw new Error("自动启停需要 dsh-fpl-core 0.5，请先更新 Core 插件");
    yield async () => {
      if (service?.dispose) await service.dispose();

    };
    config = {...config, ensureService: () => service?.start()};
    const removeNative = ctx.dshCore.registerNativeTools?.(ctx, nativeTools,
      (operation, args, execution) => applicationRequest(ctx, config, endpoint, "audio-annotation", operation, args, execution));
    yield () => removeNative?.();
    const skillScope = ctx.inject(["skills"], scope => {
      scope.effect(() => scope.skills.register({
        name: "fpl-audio-annotation", description: "录音标注工坊的读取、编辑、任务与资源交接流程。",
        source: "bundled", provider: name,
        content: readFileSync(new URL("./workflow.md", import.meta.url), "utf8"),
      }));
    });
    yield () => skillScope.dispose();
    let disposed = false,
      unregister,
      state;
    const tools = [
      {
        name: "list_projects",
        description: "列出 录音标注工坊 的项目。",
        inputSchema: {
          type: "object",
          properties: {},
          additionalProperties: false,
        },
        execute: async (_arguments, context) =>
          applicationRequest(
            ctx,
            config,
            endpoint,
            "audio-annotation",
            { method: "GET", path: "/v1/audio-annotation/projects" },
            {},
            context,
          ),
      },
      {
        name: "list_operations",
        description:
          "查看此应用的公开操作及路径参数；修改前先读取当前项目版本。",
        inputSchema: {
          type: "object",
          properties: {},
          additionalProperties: false,
        },
        execute: async () =>
          operations.map(({ operation_id, method, path }) => ({
            operation_id,
            method,
            path,
          })),
      },
      {
        name: "request",
        description:
          "调用应用的公开操作。保持原接口的版本校验与请求 ID；files 将 Core 资源 ID 作为上传文件传入。导出的文件保存为 Core 资源。",
        inputSchema: {
          type: "object",
          properties: {
            operation_id: {
              type: "string",
              enum: operations.map((o) => o.operation_id),
            },
            path: { type: "object", additionalProperties: { type: "string" } },
            query: { type: "object" },
            body: {},
            files: { type: "object", additionalProperties: { type: "string" } },
          },
          required: ["operation_id"],
          additionalProperties: false,
        },
        execute: async (arguments_, context) => {
          const operation = operations.find(
            (o) => o.operation_id === arguments_.operation_id,
          );
          if (!operation) throw new Error("应用操作未登记。");
          return applicationRequest(
            ctx,
            config,
            endpoint,
            "audio-annotation",
            operation,
            arguments_,
            context,
          );
        },
      },
      {
        name: "describe_operation",
        description: "读取指定操作的参数、请求体和引用类型定义。",
        inputSchema: {
          type: "object",
          properties: {
            operation_id: {
              type: "string",
              enum: operations.map((o) => o.operation_id),
            },
          },
          required: ["operation_id"],
          additionalProperties: false,
        },
        execute: async ({ operation_id }) => {
          const operation = operations.find(
            (o) => o.operation_id === operation_id,
          );
          if (!operation) throw new Error("应用操作未登记。");
          return describe(operation);
        },
      },
    ];
    const register = (ready) => {
      if (disposed || state === ready) return;
      unregister?.();
      unregister = ctx.dshCore.registerApplication({
        id: "audio-annotation",
        name: "录音标注工坊",
        tools,
        dashboard: {
          category: "media",
          description: "录音标注工坊独立应用服务。",
          capabilities: ["音频切分", "说话人", "转录", "标注"],
          package_name: "@dsh-plugin-fpl/dsh-audio-annotation",
          version: "0.2.0",
          icon: "audio",
          ...(ready
            ? {
                url: new URL("/apps/audio-annotation", endpoint).href,
                icon_url: new URL("/app-icon.svg", endpoint).href,
              }
            : {}),
        },
      });
      state = ready;
    };
    const probe = async () => {
      try {
        const response = await fetch(new URL("/ready", endpoint), {
          signal: AbortSignal.timeout(2000),
          redirect: "error",
        });
        const result = response.ok ? await response.json() : null;
        register(
          result?.status === "ready" &&
            result?.application === "dsh-audio-annotation",
        );
      } catch {
        register(false);
      }
    };
    register(false);
    void probe();
    const timer = setInterval(() => void probe(), 5000);
    yield () => {
      disposed = true;
      clearInterval(timer);
      unregister?.();
    };
  })();
};
