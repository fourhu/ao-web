import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";

const gets = vi.hoisted(() => new Map<string | undefined, ReturnType<typeof vi.fn>>());
vi.mock("../lib/host-clients", () => ({ clientForSessionHost: (hostId?: string) => ({ GET: gets.get(hostId) }) }));

import { RemoteDirectoryPicker } from "./RemoteDirectoryPicker";

beforeEach(() => gets.clear());

it("browses the selected host's filesystem even when hosts contain the same path", async () => {
	const a = vi.fn(async () => ({ data: { path: "/srv/todo-app", parent: "/srv", entries: [], truncated: false } }));
	const b = vi.fn(async () => ({ data: { path: "/srv/todo-app", parent: "/srv", entries: [], truncated: false } }));
	gets.set("host-a", a);
	gets.set("host-b", b);
	const onChoose = vi.fn();
	const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
	const view = render(<QueryClientProvider client={client}><RemoteDirectoryPicker hostId="host-a" hostLabel="Host A" connected initialPath="/srv/todo-app" onChoose={onChoose} onClose={vi.fn()} /></QueryClientProvider>);
	await waitFor(() => expect(a).toHaveBeenCalledWith("/api/v1/fs/dirs", { params: { query: { path: "/srv/todo-app" } }, signal: expect.any(AbortSignal) }));
	await userEvent.click(await screen.findByRole("button", { name: "Use this folder" }));
	expect(onChoose).toHaveBeenCalledWith("/srv/todo-app");
	view.unmount();
	render(<QueryClientProvider client={client}><RemoteDirectoryPicker hostId="host-b" hostLabel="Host B" connected initialPath="/srv/todo-app" onChoose={onChoose} onClose={vi.fn()} /></QueryClientProvider>);
	await waitFor(() => expect(b).toHaveBeenCalledWith("/api/v1/fs/dirs", { params: { query: { path: "/srv/todo-app" } }, signal: expect.any(AbortSignal) }));
	expect(a).toHaveBeenCalledTimes(1);
});

it("browses and selects a folder on the local daemon without a remote host", async () => {
	const get = vi.fn()
		.mockResolvedValueOnce({ data: { path: "/home/ao", parent: "/home", entries: [{ name: "project", path: "/home/ao/project", gitRepo: true }] } })
		.mockResolvedValueOnce({ data: { path: "/home/ao/project", parent: "/home/ao", entries: [] } });
	gets.set(undefined, get);
	const onChoose = vi.fn();
	render(<QueryClientProvider client={new QueryClient()}><RemoteDirectoryPicker connected onChoose={onChoose} onClose={vi.fn()} /></QueryClientProvider>);
	const user = userEvent.setup();
	await user.click(await screen.findByRole("button", { name: "project" }));
	await user.click(await screen.findByRole("button", { name: "Use this folder" }));
	expect(onChoose).toHaveBeenCalledWith("/home/ao/project");
});

it("never calls a disconnected host or selects cached folders", async () => {
	const get = vi.fn();
	gets.set("host-a", get);
	const onChoose = vi.fn();
	render(<QueryClientProvider client={new QueryClient()}><RemoteDirectoryPicker hostId="host-a" hostLabel="Host A" connected={false} onChoose={onChoose} onClose={vi.fn()} /></QueryClientProvider>);
	expect(screen.getByRole("button", { name: "Use this folder" })).toBeDisabled();
	expect(get).not.toHaveBeenCalled();
	expect(onChoose).not.toHaveBeenCalled();
});

it("validates the typed folder before selecting it instead of the displayed parent", async () => {
	const get = vi.fn()
		.mockResolvedValueOnce({ data: { path: "/code", parent: "/", entries: [], truncated: false } })
		.mockResolvedValueOnce({ data: { path: "/code/project", parent: "/code", entries: [], truncated: false } });
	gets.set(undefined, get);
	const onChoose = vi.fn();
	render(<QueryClientProvider client={new QueryClient()}><RemoteDirectoryPicker connected initialPath="/code" onChoose={onChoose} onClose={vi.fn()} /></QueryClientProvider>);
	const user = userEvent.setup();
	const path = screen.getByRole("textbox", { name: "Folder path on host" });
	await user.clear(path);
	await user.type(path, "/code/project");
	await user.click(screen.getByRole("button", { name: "Use this folder" }));
	await waitFor(() => expect(onChoose).toHaveBeenCalledExactlyOnceWith("/code/project"));
	expect(get).toHaveBeenLastCalledWith("/api/v1/fs/dirs", { params: { query: { path: "/code/project" } }, signal: expect.any(AbortSignal) });
});

it("keeps the picker open when a typed folder is invalid", async () => {
	const get = vi.fn()
		.mockResolvedValueOnce({ data: { path: "/code", parent: "/", entries: [], truncated: false } })
		.mockResolvedValueOnce({ error: { message: "Folder does not exist" } });
	gets.set(undefined, get);
	const onChoose = vi.fn();
	render(<QueryClientProvider client={new QueryClient()}><RemoteDirectoryPicker connected initialPath="/code" onChoose={onChoose} onClose={vi.fn()} /></QueryClientProvider>);
	const user = userEvent.setup();
	const path = screen.getByRole("textbox", { name: "Folder path on host" });
	await user.clear(path);
	await user.type(path, "/code/missing");
	await user.click(screen.getByRole("button", { name: "Use this folder" }));
	expect(await screen.findByRole("alert")).toBeInTheDocument();
	expect(onChoose).not.toHaveBeenCalled();
	expect(screen.getByRole("button", { name: "Use this folder" })).toBeDisabled();
});
