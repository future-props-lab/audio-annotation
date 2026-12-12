import { createWorkshopSessionHeaders } from "@fpl/core-ui/auth";

export {
  AUTH_REQUIRED_EVENT,
  notifyAuthRequired,
  notifyPermissionsChanged,
} from "@fpl/core-ui/auth";

export const APPLICATION_ID = "dsh-audio-annotation";
export const { getCsrfToken, applySessionHeaders } =
  createWorkshopSessionHeaders({
    csrfCookie:
      import.meta.env.VITE_FPL_SERVICE === "management"
        ? "fpl_management_csrf"
        : "dsh_audio_annotation_csrf",
  });
