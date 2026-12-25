const TOKEN_KEY = "randamu_user_token";

export function getToken(): string {
	return localStorage.getItem(TOKEN_KEY) ?? "";
}

export function saveToken(token: string) {
	localStorage.setItem(TOKEN_KEY, token);
}

export function clearToken() {
	localStorage.removeItem(TOKEN_KEY);
}

export class ApiError extends Error {
	status: number;
	constructor(status: number, message: string) {
		super(message);
		this.status = status;
	}
}

async function request<T>(prefix: string, path: string, init: RequestInit = {}): Promise<T> {
	const headers = new Headers(init.headers);
	const token = getToken();
	if (token) {
		headers.set("Authorization", `Bearer ${token}`);
	}
	if (init.body) {
		headers.set("Content-Type", "application/json");
	}
	const resp = await fetch(`${prefix}${path}`, { ...init, headers });
	if (resp.status === 204) {
		return undefined as T;
	}
	const text = await resp.text();
	let data: unknown = null;
	if (text) {
		try {
			data = JSON.parse(text);
		} catch {
			data = null;
		}
	}
	if (!resp.ok) {
		if (resp.status === 401 && token && getToken() === token && !path.startsWith("/auth/")) {
			clearToken();
			window.dispatchEvent(new Event("randamu:unauthorized"));
		}
		const envelope = data as { error?: { message?: string }; detail?: unknown } | null;
		const detail = typeof envelope?.detail === "string" ? envelope.detail : undefined;
		throw new ApiError(resp.status, envelope?.error?.message ?? detail ?? `HTTP ${resp.status}`);
	}
	return data as T;
}

export function api<T>(path: string, init: RequestInit = {}): Promise<T> {
	return request<T>("/app/v1", path, init);
}

export function agentApi<T>(path: string, init: RequestInit = {}): Promise<T> {
	return request<T>("/agent/v1", path, init);
}

export async function downloadAgentFile(path: string): Promise<void> {
	const headers = new Headers();
	const token = getToken();
	if (token) {
		headers.set("Authorization", `Bearer ${token}`);
	}
	const resp = await fetch(`/agent/v1/files/${path.split("/").map(encodeURIComponent).join("/")}`, { headers });
	if (!resp.ok) {
		throw new ApiError(resp.status, `HTTP ${resp.status}`);
	}
	const blob = await resp.blob();
	const url = URL.createObjectURL(blob);
	const a = document.createElement("a");
	a.href = url;
	a.download = path.split("/").pop() ?? "file";
	document.body.appendChild(a);
	a.click();
	a.remove();
	URL.revokeObjectURL(url);
}
