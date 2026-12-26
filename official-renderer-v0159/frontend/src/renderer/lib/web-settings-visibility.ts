import type { GlobalSettingsSection } from "../stores/ui-store";

// These pages require AO Cloud, mobile pairing or Electron integration.
const desktopSettings = new Set<GlobalSettingsSection>([
	"teams", "billing", "coder", "remoteHosts", "mobile",
	"browserProfiles", "computerUse", "updates", "help",
	"storage", "connectors", "apiKeys", "secrets", "compute", "diagnostics",
]);

export function isWebSettingsSectionVisible(section: GlobalSettingsSection): boolean {
	return import.meta.env.VITE_AO_WEB !== "1" || !desktopSettings.has(section);
}
