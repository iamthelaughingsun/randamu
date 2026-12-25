import { useCallback, useEffect, useMemo, useState } from "react";
import { AppBar, Tabs } from "@skeletonlabs/skeleton-react";
import { ApiError, api, clearToken, getToken, saveToken } from "./api";
import type { AppCtx, Notify } from "./ctx";
import { getTelegramWebApp } from "./telegram";
import Login from "./Login";
import Overview from "./Overview";
import Providers from "./Providers";
import UpstreamKeys from "./UpstreamKeys";
import Users from "./Users";
import Logs from "./Logs";

type Tab = "overview" | "providers" | "pool" | "users" | "logs";

export default function App() {
	const [token, setToken] = useState(getToken());
	const [tab, setTab] = useState<Tab>("overview");
	const [toast, setToast] = useState<{ text: string; kind: "error" | "success" } | null>(null);
	const [booting, setBooting] = useState(true);
	const [telegramError, setTelegramError] = useState("");
	const telegramInit = useMemo(() => getTelegramWebApp()?.initData ?? "", []);

	// Inside Telegram the Mini App logs in with signed initData instead of a
	// manually entered admin token.
	useEffect(() => {
		if (!telegramInit) {
			setBooting(false);
			return;
		}
		let cancelled = false;
		(async () => {
			try {
				const resp = await api<{ token: string }>("/auth/telegram", {
					method: "POST",
					body: JSON.stringify({ init_data: telegramInit }),
				});
				if (cancelled) {
					return;
				}
				saveToken(resp.token);
				setToken(resp.token);
			} catch (err) {
				if (cancelled) {
					return;
				}
				if (err instanceof ApiError && err.status === 403) {
					setTelegramError("Этот Telegram-аккаунт не в списке администраторов");
				} else {
					setTelegramError(err instanceof Error ? err.message : "Не удалось войти через Telegram");
				}
			} finally {
				if (!cancelled) {
					setBooting(false);
				}
			}
		})();
		return () => {
			cancelled = true;
		};
	}, [telegramInit]);

	useEffect(() => {
		if (!toast) {
			return;
		}
		const timer = setTimeout(() => setToast(null), 5000);
		return () => clearTimeout(timer);
	}, [toast]);

	const notify = useCallback<Notify>((text, kind = "error") => setToast({ text, kind }), []);
	const onUnauthorized = useCallback(() => {
		clearToken();
		setToken("");
	}, []);

	const wrap = useCallback(
		async <T,>(action: () => Promise<T>): Promise<T | undefined> => {
			try {
				return await action();
			} catch (err) {
				if (err instanceof ApiError && err.status === 401) {
					onUnauthorized();
					notify("Токен недействителен");
					return undefined;
				}
				notify(err instanceof Error ? err.message : String(err));
				return undefined;
			}
		},
		[notify, onUnauthorized],
	);

	const ctx = useMemo<AppCtx>(() => ({ notify, onUnauthorized, wrap }), [notify, onUnauthorized, wrap]);

	if (booting) {
		return (
			<div className="flex min-h-screen items-center justify-center p-4">
				<div className="card preset-filled-surface-100-900 p-4">
					<p className="opacity-60">Вход через Telegram…</p>
				</div>
			</div>
		);
	}

	if (!token) {
		return (
			<>
				<Login onLogin={setToken} telegramError={telegramError} inTelegram={Boolean(telegramInit)} />
				<Toast toast={toast} />
			</>
		);
	}

	return (
		<div className="min-h-screen">
			<AppBar>
				<AppBar.Toolbar className="grid-cols-[auto_1fr_auto]">
					<AppBar.Lead>
						<span className="text-xl font-bold">randamu</span>
					</AppBar.Lead>
					<AppBar.Headline>
						<span className="text-sm opacity-60">admin</span>
					</AppBar.Headline>
					<AppBar.Trail>
						{!telegramInit && (
							<button
								type="button"
								className="btn btn-sm preset-tonal"
								onClick={() => {
									clearToken();
									setToken("");
								}}
							>
								Выйти
							</button>
						)}
					</AppBar.Trail>
				</AppBar.Toolbar>
			</AppBar>

			<main className="mx-auto w-full max-w-7xl space-y-4 p-4">
				<Tabs value={tab} onValueChange={(details) => setTab(details.value as Tab)}>
					<Tabs.List>
						<Tabs.Trigger value="overview">Обзор</Tabs.Trigger>
						<Tabs.Trigger value="providers">Провайдеры</Tabs.Trigger>
						<Tabs.Trigger value="pool">Пул ключей</Tabs.Trigger>
						<Tabs.Trigger value="users">Пользователи</Tabs.Trigger>
						<Tabs.Trigger value="logs">Логи</Tabs.Trigger>
						<Tabs.Indicator />
					</Tabs.List>
					<Tabs.Content value="overview" className="pt-4">
						<Overview ctx={ctx} />
					</Tabs.Content>
					<Tabs.Content value="providers" className="pt-4">
						<Providers ctx={ctx} />
					</Tabs.Content>
					<Tabs.Content value="pool" className="pt-4">
						<UpstreamKeys ctx={ctx} />
					</Tabs.Content>
					<Tabs.Content value="users" className="pt-4">
						<Users ctx={ctx} />
					</Tabs.Content>
					<Tabs.Content value="logs" className="pt-4">
						<Logs ctx={ctx} />
					</Tabs.Content>
				</Tabs>
			</main>

			<Toast toast={toast} />
		</div>
	);
}

function Toast({ toast }: { toast: { text: string; kind: "error" | "success" } | null }) {
	if (!toast) {
		return null;
	}
	return (
		<div className="fixed right-4 bottom-4 z-50 max-w-sm">
			<div
				className={`card p-3 text-sm shadow-lg ${
					toast.kind === "success" ? "preset-filled-success-500" : "preset-filled-error-500"
				}`}
			>
				{toast.text}
			</div>
		</div>
	);
}
