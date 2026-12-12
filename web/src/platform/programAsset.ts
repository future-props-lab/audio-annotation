import { workshopAssets } from "@fpl/responsive-image/sources";

export const { programAsset, localBrandEnabled, brandAsset } = workshopAssets(
  "audio-annotation",
  import.meta.env.BASE_URL,
  import.meta.env.VITE_FPL_LOCAL_BRAND === "1",
);
