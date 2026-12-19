/** Capabilities advertised by the Web BFF. Missing or malformed metadata fails closed. */
export type WebCapability = "account-management" | "scm-network";

const META_NAMES: Record<WebCapability, string> = {
	"account-management": "ao-web-enable-account-management",
	"scm-network": "ao-web-enable-scm-network",
};

export function readWebCapability(capability: WebCapability, doc: Pick<Document, "querySelector">): boolean {
	return doc.querySelector(`meta[name="${META_NAMES[capability]}"]`)?.getAttribute("content") === "true";
}

export function webCapabilityEnabled(capability: WebCapability, doc: Pick<Document, "querySelector"> = document): boolean {
	// Desktop shares the renderer but has native routes and keeps its existing behavior.
	return import.meta.env.VITE_AO_WEB !== "1" || readWebCapability(capability, doc);
}
