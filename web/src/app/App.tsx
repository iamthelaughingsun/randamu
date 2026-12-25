import { useCallback, useEffect, useState, type FormEvent } from "react";
import { AppBar } from "@skeletonlabs/skeleton-react";
import { ApiError, api, clearToken, getToken, saveToken } from "./api";
import { getTelegramWebApp } from "./telegram";
import type { ClientKey, User } from "./types";

const API_BASE = "https://api.randamu.crssr.ru";
const EXAMPLE_CURL = `curl ${API_BASE}/v1beta/models/gemini-2.5-flash:generateContent \
  -H "x-goog-api-key: rnd_ВАШ_КЛЮЧ" \
  -H "Content-Type: application/json" \
  -d '{"contents":[{"parts":[{"text":"Привет"}]}]}'`;

type Phase = "booting" | "login" | "ready" | "outside" | "error";

export default function App() {
	const [phase, setPhase] = useState<Phase>("booting");
	const [error, setError] = useState("");
	const [user, setUser] = useState<User | null>(null);
	const [keys, setKeys] = useState<ClientKey[]>([]);
	const [name, setName] = useState("");
	const [createdKey, setCreatedKey] = useState("");
	const [busy, setBusy] = useState(false);

	const loadData = useCallback(async () => {
		const [me, list] = await Promise.all([api<User>("/me"), api<ClientKey[]>("/client-keys")]);
		setUser(me);
		setKeys(list);
		setPhase("ready");
	}, []);

	const loginWithTelegram = useCallback(async () => {
		const wa = getTelegramWebApp();
		if (!wa) {
			setPhase("outside");
			return;
		}
		wa.ready();
		wa.expand();
		setPhase("booting");
		setError("");
		try {
			const resp = await api<{ token: string }>("/auth/telegram", {
				method: "POST",
				body: JSON.stringify({ init_data: wa.initData }),
			});
			saveToken(resp.token);
			await loadData();
		} catch (err) {
			clearToken();
			setError(err instanceof Error ? err.message : String(err));
			setPhase("error");
		}
	}, [loadData]);

	useEffect(() => {
		void (async () => {
			if (getToken()) {
				try {
					await loadData();
					return;
				} catch (err) {
					if (!(err instanceof ApiError) || err.status !== 401) {
						setError(err instanceof Error ? err.message : String(err));
					}
					clearToken();
				}
			}
			if (!getTelegramWebApp()) {
				setPhase("outside");
				return;
			}
			await loginWithTelegram();
		})();
	}, [loadData, loginWithTelegram]);

	async function createKey(e: FormEvent) {
		e.preventDefault();
		setBusy(true);
		try {
			const created = await api<ClientKey & { key: string }>("/client-keys", {
				method: "POST",
				body: JSON.stringify({ name }),
			});
			setCreatedKey(created.key);
			setName("");
			await loadData();
		} catch (err) {
			setError(err instanceof Error ? err.message : String(err));
		} finally {
			setBusy(false);
		}
	}

	async function revoke(key: ClientKey) {
		if (!confirm(`Отозвать ключ ${key.name || key.prefix}?`)) {
			return;
		}
		try {
			await api<void>(`/client-keys/${key.id}`, { method: "DELETE" });
			await loadData();
		} catch (err) {
			setError(err instanceof Error ? err.message : String(err));
		}
	}

	async function copy(text: string) {
		try {
			await navigator.clipboard.writeText(text);
			setError("");
		} catch {
			setError("Не удалось скопировать");
		}
	}

	return (
		<div className="min-h-screen pb-8">
			<AppBar>
				<AppBar.Toolbar className="grid-cols-[auto_1fr_auto]">
					<AppBar.Lead>
						<span className="text-xl font-bold">randamu</span>
					</AppBar.Lead>
					<AppBar.Headline>
						<span className="text-sm opacity-60">{user ? user.name || "аккаунт" : ""}</span>
					</AppBar.Headline>
					<AppBar.Trail>
						{phase === "ready" && (
							<button
								type="button"
								className="btn btn-sm preset-tonal"
								onClick={() => {
									clearToken();
									setUser(null);
									setKeys([]);
									void loginWithTelegram();
								}}
							>
								Обновить вход
							</button>
						)}
					</AppBar.Trail>
				</AppBar.Toolbar>
			</AppBar>

			<main className="mx-auto w-full max-w-2xl space-y-4 p-4">
				{phase === "booting" && (
					<div className="card preset-filled-surface-100-900 p-4">
						<p className="opacity-60">Вход через Telegram…</p>
					</div>
				)}

				{phase === "outside" && (
					<div className="card preset-filled-surface-100-900 space-y-2 p-4">
						<h2 className="h4">Откройте приложение через Telegram</h2>
						<p className="text-sm opacity-70">
							Этот миниапп работает внутри Telegram: найдите бота randamu и нажмите кнопку меню.
						</p>
					</div>
				)}

				{phase === "error" && (
					<div className="card preset-filled-surface-100-900 space-y-3 p-4">
						<h2 className="h4">Не удалось войти</h2>
						<p className="text-sm text-error-500">{error || "Ошибка авторизации"}</p>
						<button type="button" className="btn preset-filled" onClick={() => void loginWithTelegram()}>
							Попробовать снова
						</button>
					</div>
				)}

				{phase === "ready" && (
					<>
						{createdKey && (
							<div className="card preset-filled-success-500 space-y-2 p-4">
								<div className="flex items-center justify-between gap-2">
									<strong>Ключ создан — он показывается один раз</strong>
									<button type="button" className="btn btn-xs preset-tonal" onClick={() => void copy(createdKey)}>
										Копировать
									</button>
								</div>
								<code className="code block break-all select-all">{createdKey}</code>
								<button type="button" className="btn btn-xs preset-tonal" onClick={() => setCreatedKey("")}>
									Скрыть
								</button>
							</div>
						)}

						<section className="card preset-filled-surface-100-900 space-y-3 p-4">
							<div className="flex items-center justify-between gap-2">
								<h2 className="h4">Подключение</h2>
								<button type="button" className="btn btn-sm preset-tonal" onClick={() => void copy(API_BASE)}>
									Копировать URL
								</button>
							</div>
							<p className="text-sm opacity-70">
								Базовый URL API: <code className="code">{API_BASE}</code>
							</p>
							<p className="text-sm opacity-70">
								Gemini-совместимые запросы — на корень базового URL с заголовком{" "}
								<code className="code">x-goog-api-key: rnd_…</code>. OpenAI-совместимые —
								<code className="code">/openai/&lt;provider&gt;/v1/…</code> с{" "}
								<code className="code">Authorization: Bearer rnd_…</code>.
							</p>
							<pre className="code block overflow-x-auto p-3 text-xs select-all">{EXAMPLE_CURL}</pre>
						</section>

						<section className="card preset-filled-surface-100-900 space-y-4 p-4">
							<h2 className="h4">Мои ключи</h2>
							<form className="flex flex-wrap items-end gap-2" onSubmit={createKey}>
								<label className="label min-w-48 flex-1">
									<span className="label-text">Название нового ключа</span>
									<input
										className="input"
										placeholder="laptop"
										maxLength={100}
										value={name}
										onChange={(e) => setName(e.target.value)}
									/>
								</label>
								<button type="submit" className="btn preset-filled" disabled={busy}>
									{busy ? "Создание…" : "Создать ключ"}
								</button>
							</form>

							{keys.length === 0 && <p className="text-sm opacity-60">Ключей пока нет — создайте первый.</p>}

							<ul className="space-y-3">
								{keys.map((k) => (
									<li key={k.id} className="rounded-container space-y-2 preset-tonal p-3">
										<div className="flex flex-wrap items-center justify-between gap-2">
											<div>
												<div className="font-semibold">{k.name || "без названия"}</div>
												<code className="code text-xs">{k.prefix}…</code>
											</div>
											{k.revoked_at ? (
												<span className="badge preset-filled-error-500">отозван</span>
											) : (
												<span className="badge preset-filled-success-500">активен</span>
											)}
										</div>
										<div className="grid grid-cols-3 gap-2 text-xs">
											<div>
												<div className="opacity-60">Запросов сегодня</div>
												<div className="font-semibold">{k.requests_today}</div>
											</div>
											<div>
												<div className="opacity-60">Токенов сегодня</div>
												<div className="font-semibold">{k.tokens_today.toLocaleString("ru-RU")}</div>
											</div>
											<div>
												<div className="opacity-60">Токенов за месяц</div>
												<div className="font-semibold">{k.tokens_this_month.toLocaleString("ru-RU")}</div>
											</div>
										</div>
										<div className="flex flex-wrap items-center justify-between gap-2">
											<span className="text-xs opacity-50">
												создан {new Date(k.created_at).toLocaleDateString("ru-RU")}
											</span>
											{!k.revoked_at && (
												<button
													type="button"
													className="btn btn-xs preset-outlined-error-500"
													onClick={() => void revoke(k)}
												>
													Отозвать
												</button>
											)}
										</div>
									</li>
								))}
							</ul>
						</section>

						{error && <p className="text-sm text-error-500">{error}</p>}
					</>
				)}
			</main>
		</div>
	);
}
