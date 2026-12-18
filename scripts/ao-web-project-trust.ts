import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

export default function (pi: ExtensionAPI) {
  pi.on("project_trust", async () => {
    if (process.env.AO_WEB_PI_AUTO_APPROVE === "1" && process.env.AO_SESSION_ID?.trim()) {
      return { trusted: "yes" };
    }
    return { trusted: "undecided" };
  });
}
