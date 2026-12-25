import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { Tabs } from "@base-ui/react/tabs";
import { ApiError, api, clearToken, getToken, saveToken } from "./api";
import { getTelegramWebApp } from "./telegram";
import Agent from "./Agent";
import Mascot from "./Mascot";
import type { ClientKey, Entitlement, Provider, UpstreamKey, User } from "./types";

const API_BASE = "https://api.randamu.crssr.ru";
const EXAMPLE_CURL = `curl ${API_BASE}/v1beta/models/gemini-2.5-flash:generateContent \
  -H "x-goog-api-key: rnd_ВАШ_КЛЮЧ" \
  -H "Content-Type: application/json" \
  -d '{"contents":[{"parts":[{"text":"Привет"}]}]}'`;

type Phase = "booting" | "ready" | "outside" | "error";
type Tab = "agent" | "contribute" | "api";
type AuthConfig = { telegram_login: boolean; bot_username: string };

function fmt(n: number): string {
	return n.toLocaleString("ru-RU");
}

function Robot({ className = "" }: { className?: string }) {
	return <Mascot className={className} />;
}

export default function App() {
	const [phase, setPhase] = useState<Phase>("booting");
	const [tab, setTab] = useState<Tab>("agent");
	const [error, setError] = useState("");
	const [user, setUser] = useState<User | null>(null);
	const [keys, setKeys] = useState<ClientKey[]>([]);
	const [entitlement, setEntitlement] = useState<Entitlement | null>(null);
	const [providers, setProviders] = useState<Provider[]>([]);
	const [upstreamKeys, setUpstreamKeys] = useState<UpstreamKey[]>([]);
	const [name, setName] = useState("");
	const [createdKey, setCreatedKey] = useState("");
	const [busy, setBusy] = useState(false);
	const [upForm, setUpForm] = useState({ provider_id: "", api_key: "", email: "", label: "" });
	const [step, setStep] = useState<1 | 2 | 3>(1);
	const [upBusy, setUpBusy] = useState(false);
	const [upError, setUpError] = useState("");
	const [authConfig, setAuthConfig] = useState<AuthConfig | null>(null);
	const widgetRef = useRef<HTMLDivElement | null>(null);

	const loadData = useCallback(async () => {
		const [me, list, ent, provs, ups] = await Promise.all([
			api<User>("/me"),
			api<ClientKey[]>("/client-keys"),
			api<Entitlement>("/entitlement"),
			api<Provider[]>("/providers"),
			api<UpstreamKey[]>("/upstream-keys"),
		]);
		setUser(me);
		setKeys(list);
		setEntitlement(ent);
		setProviders(provs);
		setUpstreamKeys(ups);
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

	const loginWithWidget = useCallback(async (widgetUser: Record<string, unknown>) => {
		setPhase("booting");
		setError("");
		try {
			const resp = await api<{ token: string }>("/auth/telegram-login", {
				method: "POST",
				body: JSON.stringify(widgetUser),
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
		if (phase !== "outside" || authConfig) {
			return;
		}
		void api<AuthConfig>("/auth/config")
			.then((cfg) => setAuthConfig(cfg))
			.catch(() => setAuthConfig({ telegram_login: false, bot_username: "" }));
	}, [phase, authConfig]);

	useEffect(() => {
		if (phase !== "outside" || !authConfig?.telegram_login || !authConfig.bot_username || !widgetRef.current) {
			return;
		}
		const container = widgetRef.current;
		const w = window as unknown as Record<string, unknown>;
		w.__randamuTelegramAuth = (u: Record<string, unknown>) => void loginWithWidget(u);
		container.innerHTML = "";
		const script = document.createElement("script");
		script.async = true;
		script.src = "https://telegram.org/js/telegram-widget.js?22";
		script.setAttribute("data-telegram-login", authConfig.bot_username);
		script.setAttribute("data-size", "large");
		script.setAttribute("data-onauth", "__randamuTelegramAuth(user)");
		script.setAttribute("data-request-access", "write");
		container.appendChild(script);
		return () => {
			container.innerHTML = "";
			delete w.__randamuTelegramAuth;
		};
	}, [phase, authConfig, loginWithWidget]);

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

	async function contributeKey(e: FormEvent) {
		e.preventDefault();
		setUpBusy(true);
		setUpError("");
		try {
			await api<UpstreamKey>("/upstream-keys", {
				method: "POST",
				body: JSON.stringify(upForm),
			});
			setUpForm({ provider_id: "", api_key: "", email: "", label: "" });
			setStep(3);
			try {
				await loadData();
			} catch {
				setUpError("Ключ отправлен, но обновить данные не удалось. Обновите приложение.");
			}
		} catch (err) {
			setUpError(err instanceof Error ? err.message : String(err));
		} finally {
			setUpBusy(false);
		}
	}

	async function removeUpstreamKey(key: UpstreamKey) {
		if (!confirm(`Убрать ключ ${key.label || key.provider_name} из пула?`)) {
			return;
		}
		try {
			await api<void>(`/upstream-keys/${key.id}`, { method: "DELETE" });
			await loadData();
		} catch (err) {
			setUpError(err instanceof Error ? err.message : String(err));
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

	const unlimited = entitlement?.unlimited ?? false;
	const agentAllowed = unlimited || (entitlement?.contributed_keys ?? 0) > 0;

	return (
		<div className="user-app min-h-screen">
			<header className="user-app-header">
				<div className="user-app-toolbar">
					<div>
						<span className="brand-name text-xl font-bold"><Robot className="brand-robot" /> randamu</span>
					</div>
					<div>
						<span className="text-sm opacity-60">{user ? user.name || "аккаунт" : ""}</span>
					</div>
					<div>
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
					</div>
				</div>
			</header>

			<main className="mx-auto w-full max-w-2xl space-y-4 p-4">
				{phase === "booting" && (
					<div className="card preset-filled-surface-100-900 p-4">
						<p className="opacity-60">Вход через Telegram…</p>
					</div>
				)}

				{phase === "outside" && (
					<div className="card preset-filled-surface-100-900 space-y-3 p-4">
						<h2 className="h4">Вход в randamu</h2>
						<p className="text-sm opacity-70">
							Войдите через Telegram или откройте приложение как миниапп из бота.
						</p>
						{authConfig?.telegram_login ? (
							<div ref={widgetRef} className="login-widget" />
						) : (
							<p className="text-sm opacity-70">
								Вход через виджет не настроен: настройте домен приложения в BotFather (/setdomain) или откройте миниапп из бота.
							</p>
						)}
						{error && <p className="text-sm text-error-500">{error}</p>}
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

						<Tabs.Root value={tab} onValueChange={(value) => setTab(value as Tab)}>
							<Tabs.List aria-label="Разделы приложения" className="bottom-nav">
								<Tabs.Tab value="agent"><span aria-hidden="true">✦</span>Агент</Tabs.Tab>
								<Tabs.Tab value="contribute"><span aria-hidden="true">◇</span>Сдать ключ</Tabs.Tab>
								<Tabs.Tab value="api"><span aria-hidden="true">⌘</span>Мой API</Tabs.Tab>
							</Tabs.List>

							<Tabs.Panel value="agent" className="pt-4">
								{agentAllowed ? (
									<Agent />
								) : (
									<div className="card preset-filled-surface-100-900 space-y-3 p-4">
										<h2 className="h4">Агент доступен после сдачи ключа</h2>
										<p className="text-sm opacity-70">
											Чтобы пользоваться ИИ-агентом, сдайте свой API-ключ провайдера в общий пул — во
											вкладке «Сдать ключ». Premium и админы могут пользоваться агентом без этого.
										</p>
										<button type="button" className="btn preset-filled" onClick={() => setTab("contribute")}>
											Сдать ключ
										</button>
									</div>
								)}
							</Tabs.Panel>

							<Tabs.Panel value="contribute" className="space-y-4 pt-4">
								<section className="card preset-filled-surface-100-900 space-y-3 p-4">
									{step !== 3 && <>
									<div className="flex flex-wrap items-center justify-between gap-2">
										<h2 className="h4">Мой вклад</h2>
										{entitlement && (
											<span
												className={`badge ${
													entitlement.rank === "user" ? "preset-tonal" : "preset-filled-success-500"
												}`}
											>
												{entitlement.rank === "premium"
													? "premium"
													: entitlement.rank === "admin"
														? "admin"
														: "участник"}
											</span>
										)}
									</div>

									{entitlement && (
										<div className="space-y-2">
											{unlimited ? (
												<p className="text-sm">
													Ваш ранг даёт <strong>безлимитный инференс</strong>.
												</p>
											) : (
												<>
													<p className="text-sm opacity-70">
														Вы получаете 70% инференса сданных ключей, остальные 30% уходят в общий пул.
													</p>
													<div className="grid grid-cols-2 gap-2 text-xs sm:grid-cols-4">
														<div>
															<div className="opacity-60">Ключей в пуле</div>
															<div className="text-base font-semibold">{entitlement.contributed_keys}</div>
														</div>
														<div>
															<div className="opacity-60">Ёмкость сегодня</div>
															<div className="text-base font-semibold">{fmt(entitlement.capacity_today)}</div>
														</div>
														<div>
															<div className="opacity-60">Ваша доля (70%)</div>
															<div className="text-base font-semibold">{fmt(entitlement.entitlement_today)}</div>
														</div>
														<div>
															<div className="opacity-60">Осталось сегодня</div>
															<div className="text-base font-semibold">{fmt(entitlement.remaining_today)}</div>
														</div>
													</div>
													{entitlement.contributed_keys === 0 && (
														<p className="text-sm text-warning-500">
															Пока вы не сдали ни одного ключа, инференс и агент недоступны. Добавьте свой
															API-ключ ниже.
														</p>
													)}
												</>
											)}
										</div>
									)}

									</>}
									<div className="contribution-flow" aria-live="polite">
										<div className="flow-progress">Шаг {step} из 3</div>
										{step === 1 && <div className="flow-panel">
											<Robot className="flow-robot" />
											<h3>Привет! Давайте добавим ключ</h3>
											<p>Выберите провайдера, чтобы поделиться доступом с сообществом.</p>
											<div className="provider-list" role="group" aria-label="Провайдер">
												{["Groq", "Gemini"].map((name) => {
													const provider = providers.find((p) => p.name.toLowerCase().includes(name.toLowerCase()) || (name === "Gemini" && p.kind === "gemini"));
													return <button key={name} type="button" className="provider-option" disabled={!provider} onClick={() => { if (provider) { setUpForm({ ...upForm, provider_id: provider.id }); setUpError(""); setStep(2); } }}><strong>{name}</strong><span>{provider ? "Выбрать →" : "Недоступен"}</span></button>;
												})}
											</div>
										</div>}
										{step === 2 && <form className="flow-panel" onSubmit={contributeKey}>
											<button type="button" className="flow-back" onClick={() => { setUpError(""); setStep(1); }}>← Назад к провайдерам</button>
											<h3>Добавьте ключ {providers.find((p) => p.id === upForm.provider_id)?.name}</h3>
											<p>Укажите API-ключ и email, связанный с аккаунтом провайдера.</p>
											<label className="label"><span className="label-text">API-ключ</span><input className="input" type="password" required autoComplete="off" placeholder="Ваш API-ключ" value={upForm.api_key} onChange={(e) => setUpForm({ ...upForm, api_key: e.target.value })} /></label>
											<label className="label"><span className="label-text">Email</span><input className="input" type="email" required autoComplete="email" placeholder="you@example.com" value={upForm.email} onChange={(e) => setUpForm({ ...upForm, email: e.target.value })} /></label>
											<label className="label"><span className="label-text">Название (необязательно)</span><input className="input" maxLength={100} value={upForm.label} onChange={(e) => setUpForm({ ...upForm, label: e.target.value })} /></label>
											<p className="flow-note">Ключ проверяется, шифруется и попадает в общий пул. Его можно убрать из пула, но нельзя посмотреть снова.</p>
											{upError && <p className="flow-error" role="alert">{upError}</p>}
											<button type="submit" className="flow-primary" disabled={upBusy || !upForm.api_key.trim() || !upForm.email.trim()}>{upBusy ? "Проверяем ключ…" : "Сдать ключ"}</button>
										</form>}
										{step === 3 && <div className="flow-panel flow-success" role="status">
											<Robot className="flow-robot flow-celebrate" />
											<h3>Спасибо за ваш вклад!</h3>
											<p>Ваш ключ добавлен в общий пул. Вместе мы делаем ИИ доступнее.</p>
											{upError && <p className="flow-error">{upError}</p>}
											<button type="button" className="flow-primary" onClick={() => { setUpError(""); setStep(1); }}>Добавить ещё ключ</button>
										</div>}
									</div>

									{step !== 3 && upstreamKeys.length > 0 && (
										<ul className="space-y-2">
											{upstreamKeys.map((k) => (
												<li key={k.id} className="rounded-container space-y-2 preset-tonal p-3">
													<div className="flex flex-wrap items-center justify-between gap-2">
														<div>
															<div className="font-semibold">
																{k.provider_name} · {k.label || "без названия"}
															</div>
															<code className="code text-xs">{k.fingerprint.slice(0, 12)}…</code>
														</div>
														<span
															className={`badge ${
																k.status === "active"
																	? "preset-filled-success-500"
																	: k.status === "invalid"
																		? "preset-filled-error-500"
																		: "preset-tonal"
															}`}
														>
															{k.status}
														</span>
													</div>
													<div className="flex flex-wrap items-center justify-between gap-2 text-xs">
														<span className="opacity-70">
															сегодня: {fmt(k.tokens_today)} / {k.capacity_today ? fmt(k.capacity_today) : "∞"}{" "}
															токенов
														</span>
														<button
															type="button"
															className="btn btn-xs preset-outlined-error-500"
															onClick={() => void removeUpstreamKey(k)}
														>
															Убрать из пула
														</button>
													</div>
												</li>
											))}
										</ul>
									)}
								</section>
							</Tabs.Panel>

							<Tabs.Panel value="api" className="space-y-4 pt-4">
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
										<code className="code">Authorization: Bearer ***</code>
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
														<div className="font-semibold">{fmt(k.tokens_today)}</div>
													</div>
													<div>
														<div className="opacity-60">Токенов за месяц</div>
														<div className="font-semibold">{fmt(k.tokens_this_month)}</div>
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
							</Tabs.Panel>
						</Tabs.Root>

						{error && <p className="text-sm text-error-500">{error}</p>}
					</>
				)}
			</main>
		</div>
	);
}
