import { fileBrowser } from "@platform/fileBrowser";
import { createRoot } from "react-dom/client";
import { CoreWorkspace, configureCorePlatform } from "@fpl/core-ui";
import "@fpl/core-ui/style.css";
configureCorePlatform({
  apiPrefix: "/v1/core",
  routePrefix: "/core",
  csrfCookie: "dsh_audio_annotation_csrf",
  brandAsset: "/app-icon.svg",
  assetPrefix: "/core-assets",
  localBrand: import.meta.env.VITE_FPL_LOCAL_BRAND === "1",
  product: {
    fileBrowser,
    name: "录音标注工坊",
    projectsUrl: "/apps/audio-annotation",
  },
});
createRoot(document.getElementById("root")!).render(<CoreWorkspace />);
