export interface TelegramWebApp {
	initData: string;
	ready: () => void;
	expand: () => void;
}

export function getTelegramWebApp(): TelegramWebApp | null {
	const app =
		typeof window !== "undefined"
			? (window as unknown as { Telegram?: { WebApp?: TelegramWebApp } }).Telegram?.WebApp
			: undefined;
	return app && app.initData ? app : null;
}
