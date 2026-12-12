import { expect, it } from "vitest";
import { mergeConfig } from "vite";
import config from "../vite.config";

it("routes the standalone /v1 proxy to the annotation service by default", () => {
  expect(config.server?.proxy?.["/v1"]).toMatchObject({
    target: "http://127.0.0.1:9366",
    ws: true,
  });
});

it("allows an explicit development proxy target without losing WebSocket support", () => {
  const target = "http://127.0.0.1:32127";
  const explicit = mergeConfig(config, {
    server: { proxy: { "/v1": { target } } },
  });
  expect(explicit.server.proxy["/v1"]).toMatchObject({ target, ws: true });
});
