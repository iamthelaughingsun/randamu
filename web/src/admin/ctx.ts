export interface Notify {
	(text: string, kind?: "error" | "success"): void;
}

export interface AppCtx {
	notify: Notify;
	onUnauthorized: () => void;
	// wrap runs an async action, reports its error and logs out on 401.
	wrap: <T>(action: () => Promise<T>) => Promise<T | undefined>;
}

export function formatTime(value?: string): string {
	if (!value) {
		return "—";
	}
	const d = new Date(value);
	if (Number.isNaN(d.getTime())) {
		return value;
	}
	return d.toLocaleString("ru-RU", { dateStyle: "short", timeStyle: "medium" });
}

export function shortID(id?: string): string {
	return id ? id.slice(0, 8) : "—";
}

export function formatNumber(value: number): string {
	return value.toLocaleString("ru-RU");
}
