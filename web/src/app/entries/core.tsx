import { lazy } from "react";
import { fileBrowser } from "@platform/fileBrowser";
import { createRoot } from "react-dom/client";
import { CoreWorkspace, configureCorePlatform } from "@fpl/core-ui";
import "@fpl/core-ui/style.css";
const ProductHome = lazy(
  () => import("@features/audio-annotation/home/AudioHome"),
);
configureCorePlatform({
  apiPrefix: "/v1/core",
  routePrefix: "/core",
  csrfCookie: "dsh_audio_annotation_csrf",
  brandAsset: import.meta.env.VITE_FPL_LOCAL_BRAND === "1"
    ? "/brand/audio-annotation-mark.png"
    : "/app-icon.svg",
  assetPrefix: "/core-assets",
  localBrand: import.meta.env.VITE_FPL_LOCAL_BRAND === "1",
  product: {
    application: "dsh-audio-annotation",
    fileBrowser,
    name: "录音标注工坊",
    projectsUrl: "/apps/audio-annotation",
  },
});
createRoot(document.getElementById("root")!).render(
  <CoreWorkspace home={ProductHome} />,
);
