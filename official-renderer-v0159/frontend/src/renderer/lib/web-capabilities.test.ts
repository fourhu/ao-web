import { describe, expect, it } from "vitest";
import { readWebCapability } from "./web-capabilities";

describe("webCapabilityEnabled", () => {
	it("fails closed when metadata is missing or malformed", () => {
		const doc = { querySelector: () => ({ getAttribute: () => "1" }) } as unknown as Document;
		expect(readWebCapability("account-management", { querySelector: () => null })).toBe(false);
		expect(readWebCapability("scm-network", doc)).toBe(false);
	});

	it("requires the literal true value", () => {
		const doc = { querySelector: () => ({ getAttribute: () => "true" }) } as unknown as Document;
		expect(readWebCapability("account-management", doc)).toBe(true);
	});
});
