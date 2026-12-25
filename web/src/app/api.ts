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

export async function api<T>(path: string, init: RequestInit = {}): Promise<T> {
	const headers = new Headers(init.headers);
	const token = getToken();
	if (token) {
		headers.set("Authorization", `Bearer ${token}`);
	}
	if (init.body) {
		headers.set("Content-Type", "application/json");
	}
	const resp = await fetch(`/app/v1${path}`, { ...init, headers });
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
		const envelope = data as { error?: { message?: string } } | null;
		throw new ApiError(resp.status, envelope?.error?.message ?? `HTTP ${resp.status}`);
	}
	return data as T;
}
