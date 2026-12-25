export interface TelegramWebApp {
	initData: string;
	initDataUnsafe?: {
		user?: { id: number; first_name?: string; username?: string };
	};
	ready: () => void;
	expand: () => void;
}

declare global {
	interface Window {
		Telegram?: { WebApp?: TelegramWebApp };
	}
}

export function getTelegramWebApp(): TelegramWebApp | null {
	const app = typeof window !== "undefined" ? window.Telegram?.WebApp : undefined;
	return app && app.initData ? app : null;
}

export function getTelegramWebAppRaw(): TelegramWebApp | null {
	return typeof window !== "undefined" ? (window.Telegram?.WebApp ?? null) : null;
}

export function initTelegram() {
	const app = getTelegramWebAppRaw();
	if (app) {
		app.ready();
		app.expand();
	}
}
