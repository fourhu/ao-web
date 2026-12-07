// ao-web keeps the browser fallback but opts into real same-origin daemon data.
// The upstream preview/dev mode remains unchanged when VITE_AO_WEB is absent.
export const usesPreviewWorkspaceData = import.meta.env.VITE_NO_ELECTRON === "1" && import.meta.env.VITE_AO_WEB !== "1";
