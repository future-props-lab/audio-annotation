import { brandAsset, localBrandEnabled } from "@platform/programAsset";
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
  brandAsset,
  assetPrefix: "/core-assets",
  localBrand: localBrandEnabled,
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
