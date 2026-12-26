import { useCallback, useEffect, useRef, useState } from "react";
import { api, ApiError, clearToken, getToken, saveToken } from "./api";
import { getTelegramWebApp } from "./telegram";
import type { ClientKey, Entitlement, Provider, UpstreamKey, User } from "./types";
import { Avatar } from "./HeroState";
import { classes, type GameProfile, type Hero } from "./hero";

type Account = {
	game: GameProfile;
	user: User;
	keys: ClientKey[];
	entitlement: Entitlement;
	providers: Provider[];
	upstreamKeys: UpstreamKey[];
};

type LoginData = Record<string, unknown>;
const inTelegram = /(?:^#|[?&])tgWebAppData=/.test(location.hash) || Boolean(getTelegramWebApp());
let webAppScript: Promise<void> | undefined;

async function telegram() {
	if (inTelegram && !getTelegramWebApp()) {
		webAppScript ??= new Promise<void>((resolve, reject) => {
			const script = document.createElement("script");
			script.src = "https://telegram.org/js/telegram-web-app.js";
			script.onload = () => resolve();
			script.onerror = () => {
				webAppScript = undefined;
				reject(new Error("Не удалось загрузить Telegram"));
			};
			document.head.appendChild(script);
		});
		await webAppScript;
	}
	const wa = getTelegramWebApp();
	wa?.ready();
	wa?.expand();
	return wa;
}

export function useSession() {
	const [account, setAccount] = useState<Account | null>(null);
	const [busy, setBusy] = useState(() => Boolean(inTelegram || getToken()));
	const [error, setError] = useState("");
	const [showLogin, setShowLogin] = useState(false);
	const pending = useRef<AbortController | null>(null);

	const reload = useCallback(async () => {
		const token = getToken();
		const [user, keys, entitlement, providers, upstreamKeys, game] = await Promise.all([
			api<User>("/me"), api<ClientKey[]>("/client-keys"), api<Entitlement>("/entitlement"),
			api<Provider[]>("/providers"), api<UpstreamKey[]>("/upstream-keys"),
			api<GameProfile>("/game"),
		]);
		if (token === getToken()) setAccount({ user, keys, entitlement, providers, upstreamKeys, game });
	}, []);

	const refreshQuota = useCallback(async () => {
		const token = getToken();
		const entitlement = await api<Entitlement>("/entitlement");
		if (token === getToken()) setAccount(old => old && { ...old, entitlement });
	}, []);

	const login = useCallback(async (widget?: LoginData, restore = false) => {
		pending.current?.abort();
		const controller = new AbortController();
		pending.current = controller;
		const { signal } = controller;
		setBusy(true);
		setError("");
		try {
			const wa = await telegram();
			if (signal.aborted) return;
			if (getToken() && restore) {
				try {
					await reload();
					return;
				} catch (err) {
					if (!(err instanceof ApiError && err.status === 401)) throw err;
				}
			}
			if (widget || wa) {
				const { token } = await api<{ token: string }>(widget ? "/auth/telegram-login" : "/auth/telegram", {
					method: "POST", body: JSON.stringify(widget ?? { init_data: wa?.initData }), signal,
				});
				saveToken(token);
			} else if (!getToken()) {
				setShowLogin(true);
				return;
			}
			await reload();
			setShowLogin(false);
		} catch {
			if (!signal.aborted) {
				setError("Не удалось войти. Проверьте соединение или откройте приложение заново.");
				setShowLogin(true);
			}
		} finally {
			if (!signal.aborted) setBusy(false);
		}
	}, [reload]);

	useEffect(() => {
		function expired() {
			setAccount(null);
			setError("Сессия истекла. Войдите снова.");
			setShowLogin(true);
		}
		window.addEventListener("randamu:unauthorized", expired);
		if (getToken() || inTelegram) void login(undefined, true);
		return () => {
			pending.current?.abort();
			window.removeEventListener("randamu:unauthorized", expired);
		};
	}, [login]);

	function logout() {
		pending.current?.abort();
		clearToken();
		setAccount(null);
		setError("");
	}

	const [guestHero, setGuestHero] = useState<Hero | null>(() => {
		const raw = localStorage.getItem("randamu:guest-hero");
		if (!raw) return null;
		try {
			const hero: Hero = JSON.parse(raw);
			return typeof hero?.name === "string" && Object.hasOwn(classes, hero.class) ? hero : null;
		} catch {
			return null;
		}
	});

	async function saveHero({ cosmetic: _cosmetic, ...hero }: Hero) {
		if (!account) {
			localStorage.setItem("randamu:guest-hero", JSON.stringify(hero));
			setGuestHero(hero);
			return;
		}
		const token = getToken();
		const result = await api<Pick<User, "character" | "hero_level">>("/character", {
			method: "PUT", body: JSON.stringify(hero),
		});
		if (token === getToken()) setAccount(old => old && old.user.id === account.user.id
			? { ...old, user: { ...old.user, ...result } } : old);
	}

	return { account, busy, error, reload, refreshQuota, login, logout, showLogin, setShowLogin, guestHero, saveHero };
}

interface LoginProps {
	login: (data?: LoginData) => Promise<void>;
	busy: boolean;
	error: string;
}

export function Login({ login, busy, error }: LoginProps) {
	const widget = useRef<HTMLDivElement>(null);
	const [retry, setRetry] = useState(0);
	const [status, setStatus] = useState("");
	const [failed, setFailed] = useState(false);
	const [bot, setBot] = useState("");
	useEffect(() => {
		if (busy || inTelegram || getToken()) return;
		const container = widget.current!;
		const w = window as Window & { __randamuTelegramAuth?: (data: LoginData) => void };
		const ctrl = new AbortController();
		setFailed(false);
		setStatus("Подключение к Telegram…");
		function unavailable() {
			if (ctrl.signal.aborted) return;
			setFailed(true);
			setStatus("Сервис входа недоступен. Проверьте соединение или откройте мини-приложение из бота.");
		}
		void api<{ telegram_login: boolean; bot_username: string }>("/auth/config", { signal: ctrl.signal }).then(cfg => {
			if (ctrl.signal.aborted) return;
			if (!cfg.telegram_login || !cfg.bot_username) {
				setStatus("Вход в браузере не настроен. Откройте мини-приложение из Telegram-бота.");
				return;
			}
			setBot(cfg.bot_username);
			w.__randamuTelegramAuth = data => void login(data);
			const script = document.createElement("script");
			script.src = "https://telegram.org/js/telegram-widget.js?22";
			script.dataset.telegramLogin = cfg.bot_username;
			script.dataset.size = "large";
			script.dataset.onauth = "__randamuTelegramAuth(user)";
			script.onload = () => setStatus("");
			script.onerror = unavailable;
			container.appendChild(script);
		}).catch(unavailable);
		return () => {
			ctrl.abort();
			container.replaceChildren();
			delete w.__randamuTelegramAuth;
		};
	}, [busy, login, retry]);

	return <div className="dialog-body login">
		<Avatar size={80} portrait={false} />
		<h2>Вход в randamu</h2>
		<p>Войдите через Telegram, чтобы отправлять сообщения, сохранять чаты и работать с файлами.</p>
		{error && <p role="alert">{error}</p>}
		{busy ? <p role="status">Входим…</p> : (inTelegram || getToken()) ? (
			<button className="primary" onClick={() => void login()}>Повторить вход</button>
		) : <>
			{status && <p role="status">{status}</p>}
			<div ref={widget} />
			{failed && <button className="primary" onClick={() => setRetry(retry + 1)}>Повторить</button>}
			{bot && <a href={`https://t.me/${bot}`} target="_blank" rel="noreferrer">Открыть бота в Telegram</a>}
		</>}
	</div>;
}
