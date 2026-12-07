import { parseDaemonProbe } from "../../shared/daemon-attach";
import type { DaemonStatus } from "../../shared/daemon-status";

/** Browser-only daemon probe. Electron keeps using its preload supervisor. */
export async function readWebDaemonStatus(): Promise<DaemonStatus> {
	try {
		const response = await fetch("/healthz", { cache: "no-store" });
		if (!response.ok) {
			return {
				state: "error",
				code: "daemon_unreachable",
				message: `AO daemon health check returned HTTP ${response.status}.`,
			};
		}
		const probe = parseDaemonProbe("healthz", await response.json().catch(() => null));
		if (!probe) {
			return {
				state: "error",
				code: "identity_mismatch",
				message: "AO daemon health check returned an invalid payload.",
			};
		}
		const port = Number(window.location.port) || (window.location.protocol === "https:" ? 443 : 80);
		return {
			state: "ready",
			port,
			pid: probe.pid,
			executablePath: probe.executablePath,
			workingDirectory: probe.workingDirectory,
		};
	} catch (error) {
		return {
			state: "error",
			code: "daemon_unreachable",
			message: error instanceof Error ? error.message : "AO daemon health check failed.",
		};
	}
}
