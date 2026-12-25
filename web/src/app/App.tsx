import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import {
	Bot,
	Check,
	Copy,
	KeyRound,
	LogIn,
	Plus,
	RotateCcw,
	Terminal,
	Trash2,
	Upload,
} from "lucide-react";
import SmoothTab, { type SwipeTabItem } from "@/components/kokonutui/smooth-tab";
import LiquidGauge from "@/components/kokonutui/liquid-gauge";
import Agent from "./Agent";
import Mascot from "./Mascot";
import { ApiError, api, clearToken, getToken, saveToken } from "./api";
import { getTelegramWebApp } from "./telegram";
import type { ClientKey, Entitlement, Provider, UpstreamKey, User } from "./types";

const API_BASE = "https://api.randamu.crssr.ru";
const EXAMPLE_CURL = `curl ${API_BASE}/v1beta/models/gemini-3.5-flash-lite:generateContent \\
  -H "x-goog-api-key: ***" \\
  -H "Content-Type: application/json" \\
  -d '{"contents":[{"parts":[{"text":"Привет"}]}]}'`;

type Phase = "booting" | "ready" | "outside" | "error";
type Tab = "agent" | "contribute" | "api";
type AuthConfig = { telegram_login: boolean; bot_username: string };

const inputCls =
	"w-full rounded-xl border border-zinc-200 bg-white px-3 py-2.5 text-sm text-zinc-900 outline-none transition focus:border-zinc-400 dark:border-white/10 dark:bg-white/[0.04] dark:text-zinc-100 dark:placeholder:text-zinc-500 dark:focus:border-white/30";
const primaryBtn =
	"inline-flex items-center justify-center gap-2 rounded-xl bg-zinc-900 px-4 py-2.5 text-sm font-medium text-white transition hover:bg-zinc-800 disabled:pointer-events-none disabled:opacity-40 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-white";
const ghostBtn =
	"inline-flex items-center justify-center gap-1.5 rounded-full px-3 py-1.5 text-xs text-zinc-500 transition hover:bg-zinc-100 hover:text-zinc-900 disabled:pointer-events-none disabled:opacity-40 dark:text-zinc-400 dark:hover:bg-white/[0.06] dark:hover:text-zinc-100";
const cardCls = "rounded-2xl border border-zinc-200 bg-white p-4 dark:border-white/10 dark:bg-white/[0.03]";

function fmt(n: number): string {
	return n.toLocaleString("ru-RU");
}

function rankLabel(rank: string): string {
	return rank === "premium" ? "premium" : rank === "admin" ? "admin" : "участник";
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
	const [copied, setCopied] = useState("");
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

	const loginWithWidget = useCallback(
		async (widgetUser: Record<string, unknown>) => {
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
		},
		[loadData],
	);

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

	async function copy(text: string, key: string) {
		try {
			await navigator.clipboard.writeText(text);
			setCopied(key);
			window.setTimeout(() => setCopied((v) => (v === key ? "" : v)), 1600);
			setError("");
		} catch {
			setError("Не удалось скопировать");
		}
	}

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

	const unlimited = entitlement?.unlimited ?? false;
	const agentAllowed = unlimited || (entitlement?.contributed_keys ?? 0) > 0;
	const remainingPct =
		entitlement && entitlement.entitlement_today > 0
			? Math.max(0, Math.min(100, Math.round((entitlement.remaining_today / entitlement.entitlement_today) * 100)))
			: 0;

	const agentTab = (
		<div className="h-full">
			{agentAllowed ? (
				<Agent />
			) : (
				<div className={`${cardCls} flex flex-col items-center gap-4 py-10 text-center`}>
					<Mascot className="size-20 object-contain" />
					<div className="space-y-1.5">
						<h2 className="text-base font-semibold">Агент доступен после сдачи ключа</h2>
						<p className="mx-auto max-w-xs text-sm text-zinc-500">
							Сдайте API-ключ провайдера в общий пул — и получите доступ к агенту и инференсу. Premium и админы могут
							пользоваться без этого.
						</p>
					</div>
					<button type="button" className={primaryBtn} onClick={() => setTab("contribute")}>
						<KeyRound className="size-4" />
						Сдать ключ
					</button>
				</div>
			)}
		</div>
	);

	const contributeTab = (
		<div className="space-y-4 pb-2">
			{step !== 3 && (
				<div className={cardCls}>
					<div className="mb-3 flex items-center justify-between gap-2">
						<h2 className="text-base font-semibold">Мой вклад</h2>
						{entitlement && (
							<span
								className={`rounded-full px-2.5 py-0.5 text-[11px] font-medium ${
									entitlement.rank === "user"
										? "bg-zinc-100 text-zinc-600 dark:bg-white/[0.06] dark:text-zinc-300"
										: "bg-emerald-500/15 text-emerald-600 dark:text-emerald-400"
								}`}
							>
								{rankLabel(entitlement.rank)}
							</span>
						)}
					</div>

					{entitlement && (
						<div className="space-y-3">
							{unlimited ? (
								<p className="text-sm text-zinc-600 dark:text-zinc-400">
									Ваш ранг даёт <strong className="text-zinc-900 dark:text-zinc-100">безлимитный инференс</strong>.
								</p>
							) : (
								<>
									<p className="text-sm text-zinc-600 dark:text-zinc-400">
										Вы получаете 70% инференса сданных ключей, остальные 30% уходят в общий пул.
									</p>
									<div className="grid grid-cols-3 gap-2 text-center">
										<div className="rounded-xl bg-zinc-50 p-2.5 dark:bg-white/[0.04]">
											<div className="text-[11px] text-zinc-500">Ключей в пуле</div>
											<div className="mt-0.5 text-base font-semibold tabular-nums">{entitlement.contributed_keys}</div>
										</div>
										<div className="rounded-xl bg-zinc-50 p-2.5 dark:bg-white/[0.04]">
											<div className="text-[11px] text-zinc-500">Доля (70%)</div>
											<div className="mt-0.5 text-base font-semibold tabular-nums">
												{fmt(entitlement.entitlement_today)}
											</div>
										</div>
										<div className="rounded-xl bg-zinc-50 p-2.5 dark:bg-white/[0.04]">
											<div className="text-[11px] text-zinc-500">Осталось</div>
											<div className="mt-0.5 text-base font-semibold tabular-nums">
												{fmt(entitlement.remaining_today)}
											</div>
										</div>
									</div>
									{entitlement.entitlement_today > 0 && (
										<LiquidGauge
											readOnly
											value={remainingPct}
											label="Осталось сегодня"
											total={entitlement.entitlement_today}
											unit="токенов"
											warnAt={101}
											className="w-full rounded-2xl"
										/>
									)}
									{entitlement.contributed_keys === 0 && (
										<p className="text-sm text-amber-600 dark:text-amber-400">
											Пока вы не сдали ни одного ключа, инференс и агент недоступны. Добавьте свой API-ключ ниже.
										</p>
									)}
								</>
							)}
						</div>
					)}
				</div>
			)}

			<div className="rounded-2xl border border-zinc-200 bg-white p-4 dark:border-white/10 dark:bg-zinc-900" aria-live="polite">
				<div className="mb-3 text-[11px] font-medium uppercase tracking-wider text-zinc-500">
					Шаг {step} из 3
				</div>

				{step === 1 && (
					<div className="space-y-4">
						<Mascot className="size-16 object-contain" />
						<div className="space-y-1">
							<h3 className="text-base font-semibold">Привет! Давайте добавим ключ</h3>
							<p className="text-sm text-zinc-500">Выберите провайдера, чтобы поделиться доступом с сообществом.</p>
						</div>
						<div className="grid gap-2" role="group" aria-label="Провайдер">
							{["Groq", "Gemini"].map((providerName) => {
								const provider = providers.find(
									(p) =>
										p.name.toLowerCase().includes(providerName.toLowerCase()) ||
										(providerName === "Gemini" && p.kind === "gemini"),
								);
								return (
									<button
										key={providerName}
										type="button"
										disabled={!provider}
										onClick={() => {
											if (provider) {
												setUpForm({ ...upForm, provider_id: provider.id });
												setUpError("");
												setStep(2);
											}
										}}
										className="flex items-center justify-between gap-3 rounded-xl border border-zinc-200 bg-white px-4 py-3 text-left transition-colors hover:border-zinc-300 hover:bg-zinc-50 disabled:opacity-50 dark:border-white/10 dark:bg-white/[0.03] dark:hover:bg-white/[0.06]"
									>
										<span className="font-medium">{providerName}</span>
										<span className="text-xs text-zinc-500">{provider ? "Выбрать →" : "Недоступен"}</span>
									</button>
								);
							})}
						</div>
					</div>
				)}

				{step === 2 && (
					<form className="space-y-4" onSubmit={contributeKey}>
						<button
							type="button"
							className={ghostBtn}
							onClick={() => {
								setUpError("");
								setStep(1);
							}}
						>
							← Назад к провайдерам
						</button>
						<div className="space-y-1">
							<h3 className="text-base font-semibold">
								Добавьте ключ {providers.find((p) => p.id === upForm.provider_id)?.name}
							</h3>
							<p className="text-sm text-zinc-500">Укажите API-ключ и email, связанный с аккаунтом провайдера.</p>
						</div>
						<label className="block space-y-1.5">
							<span className="text-xs font-medium text-zinc-500">API-ключ</span>
							<input
								className={inputCls}
								type="password"
								required
								autoComplete="off"
								placeholder="Ваш API-ключ"
								value={upForm.api_key}
								onChange={(e) => setUpForm({ ...upForm, api_key: e.target.value })}
							/>
						</label>
						<label className="block space-y-1.5">
							<span className="text-xs font-medium text-zinc-500">Email</span>
							<input
								className={inputCls}
								type="email"
								required
								autoComplete="email"
								placeholder="you@example.com"
								value={upForm.email}
								onChange={(e) => setUpForm({ ...upForm, email: e.target.value })}
							/>
						</label>
						<label className="block space-y-1.5">
							<span className="text-xs font-medium text-zinc-500">Название (необязательно)</span>
							<input
								className={inputCls}
								maxLength={100}
								value={upForm.label}
								onChange={(e) => setUpForm({ ...upForm, label: e.target.value })}
							/>
						</label>
						<p className="text-xs text-zinc-500">
							Ключ проверяется, шифруется и попадает в общий пул. Его можно убрать из пула, но нельзя посмотреть снова.
						</p>
						{upError && (
							<p className="text-xs text-rose-500" role="alert">
								{upError}
							</p>
						)}
						<button
							type="submit"
							className={`${primaryBtn} w-full`}
							disabled={upBusy || !upForm.api_key.trim() || !upForm.email.trim()}
						>
							<Upload className="size-4" />
							{upBusy ? "Проверяем ключ…" : "Сдать ключ"}
						</button>
					</form>
				)}

				{step === 3 && (
					<div className="flex flex-col items-center gap-4 py-4 text-center" role="status">
						<Mascot className="size-24 object-contain" />
						<div className="space-y-1.5">
							<h3 className="text-lg font-semibold">Спасибо за ваш вклад!</h3>
							<p className="mx-auto max-w-xs text-sm text-zinc-500">
								Ваш ключ добавлен в общий пул. Вместе мы делаем ИИ доступнее.
							</p>
						</div>
						{upError && <p className="text-xs text-rose-500">{upError}</p>}
						<div className="flex flex-wrap items-center justify-center gap-2">
							<button
								type="button"
								className={primaryBtn}
								onClick={() => {
									setUpError("");
									setStep(1);
								}}
							>
								<Plus className="size-4" />
								Добавить ещё ключ
							</button>
							{agentAllowed && (
								<button type="button" className={ghostBtn} onClick={() => setTab("agent")}>
									<Bot className="size-4" />
									Перейти к агенту
								</button>
							)}
						</div>
					</div>
				)}
			</div>

			{step !== 3 && upstreamKeys.length > 0 && (
				<ul className="space-y-2">
					{upstreamKeys.map((k) => (
						<li key={k.id} className={cardCls}>
							<div className="flex flex-wrap items-center justify-between gap-2">
								<div className="min-w-0">
									<div className="truncate text-sm font-medium">
										{k.provider_name} · {k.label || "без названия"}
									</div>
									<code className="text-[11px] text-zinc-500">{k.fingerprint.slice(0, 12)}…</code>
								</div>
								<span
									className={`rounded-full px-2 py-0.5 text-[11px] ${
										k.status === "active"
											? "bg-emerald-500/15 text-emerald-600 dark:text-emerald-400"
											: k.status === "invalid"
												? "bg-rose-500/15 text-rose-600 dark:text-rose-400"
												: "bg-zinc-100 text-zinc-600 dark:bg-white/[0.06] dark:text-zinc-300"
									}`}
								>
									{k.status}
								</span>
							</div>
							<div className="mt-2 flex items-center justify-between gap-2 text-xs text-zinc-500">
								<span>
									сегодня: {fmt(k.tokens_today)} / {k.capacity_today ? fmt(k.capacity_today) : "∞"} токенов
								</span>
								<button
									type="button"
									className="inline-flex items-center gap-1 rounded-full px-2 py-1 text-rose-600 transition-colors hover:bg-rose-500/10 dark:text-rose-400"
									onClick={() => void removeUpstreamKey(k)}
								>
									<Trash2 className="size-3" />
									Убрать
								</button>
							</div>
						</li>
					))}
				</ul>
			)}
		</div>
	);

	const apiTab = (
		<div className="space-y-4 pb-2">
			{createdKey && (
				<div className="space-y-2 rounded-2xl border border-emerald-500/25 bg-emerald-500/10 p-4">
					<div className="flex items-center justify-between gap-2">
						<strong className="text-sm text-emerald-700 dark:text-emerald-300">
							Ключ создан — он показывается один раз
						</strong>
						<button type="button" className={ghostBtn} onClick={() => void copy(createdKey, "created")}>
							{copied === "created" ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
							{copied === "created" ? "Скопировано" : "Копировать"}
						</button>
					</div>
					<code className="block break-all rounded-lg bg-black/20 p-2 text-xs select-all">{createdKey}</code>
					<button type="button" className={ghostBtn} onClick={() => setCreatedKey("")}>
						Скрыть
					</button>
				</div>
			)}

			<section className={cardCls}>
				<div className="mb-3 flex items-center justify-between gap-2">
					<h2 className="flex items-center gap-2 text-base font-semibold">
						<Terminal className="size-4" />
						Подключение
					</h2>
					<button type="button" className={ghostBtn} onClick={() => void copy(API_BASE, "url")}>
						{copied === "url" ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
						{copied === "url" ? "Скопировано" : "URL"}
					</button>
				</div>
				<p className="text-sm text-zinc-600 dark:text-zinc-400">
					Базовый URL API:{" "}
					<code className="rounded bg-zinc-100 px-1.5 py-0.5 text-xs dark:bg-white/[0.06]">{API_BASE}</code>
				</p>
				<p className="mt-2 text-sm text-zinc-600 dark:text-zinc-400">
					Gemini-совместимые запросы — на корень базового URL с заголовком{" "}
					<code className="rounded bg-zinc-100 px-1.5 py-0.5 text-xs dark:bg-white/[0.06]">x-goog-api-key: ***</code>.
					OpenAI-совместимые —{" "}
					<code className="rounded bg-zinc-100 px-1.5 py-0.5 text-xs dark:bg-white/[0.06]">
						/openai/&lt;provider&gt;/v1/…
					</code>{" "}
					с{" "}
					<code className="rounded bg-zinc-100 px-1.5 py-0.5 text-xs dark:bg-white/[0.06]">
						Authorization: Bearer ***
					</code>
				</p>
				<pre className="mt-3 overflow-x-auto rounded-xl bg-zinc-50 p-3 text-[11px] leading-relaxed select-all dark:bg-black/30">
					{EXAMPLE_CURL}
				</pre>
			</section>

			<section className={`${cardCls} space-y-4`}>
				<h2 className="text-base font-semibold">Мои ключи</h2>
				<form className="flex flex-wrap items-end gap-2" onSubmit={createKey}>
					<label className="block min-w-48 flex-1 space-y-1.5">
						<span className="text-xs font-medium text-zinc-500">Название нового ключа</span>
						<input
							className={inputCls}
							placeholder="laptop"
							maxLength={100}
							value={name}
							onChange={(e) => setName(e.target.value)}
						/>
					</label>
					<button type="submit" className={primaryBtn} disabled={busy}>
						<Plus className="size-4" />
						{busy ? "Создание…" : "Создать ключ"}
					</button>
				</form>

				{keys.length === 0 && <p className="text-sm text-zinc-500">Ключей пока нет — создайте первый.</p>}

				<ul className="space-y-3">
					{keys.map((k) => (
						<li key={k.id} className="rounded-xl border border-zinc-200 p-3 dark:border-white/10 dark:bg-white/[0.02]">
							<div className="flex flex-wrap items-center justify-between gap-2">
								<div>
									<div className="text-sm font-medium">{k.name || "без названия"}</div>
									<code className="text-[11px] text-zinc-500">{k.prefix}…</code>
								</div>
								{k.revoked_at ? (
									<span className="rounded-full bg-rose-500/15 px-2 py-0.5 text-[11px] text-rose-600 dark:text-rose-400">
										отозван
									</span>
								) : (
									<span className="rounded-full bg-emerald-500/15 px-2 py-0.5 text-[11px] text-emerald-600 dark:text-emerald-400">
										активен
									</span>
								)}
							</div>
							<div className="mt-3 grid grid-cols-3 gap-2 text-center text-xs">
								<div className="rounded-lg bg-zinc-50 p-2 dark:bg-white/[0.04]">
									<div className="text-zinc-500">Запросов</div>
									<div className="font-semibold tabular-nums">{k.requests_today}</div>
								</div>
								<div className="rounded-lg bg-zinc-50 p-2 dark:bg-white/[0.04]">
									<div className="text-zinc-500">Токенов сегодня</div>
									<div className="font-semibold tabular-nums">{fmt(k.tokens_today)}</div>
								</div>
								<div className="rounded-lg bg-zinc-50 p-2 dark:bg-white/[0.04]">
									<div className="text-zinc-500">За месяц</div>
									<div className="font-semibold tabular-nums">{fmt(k.tokens_this_month)}</div>
								</div>
							</div>
							<div className="mt-2 flex flex-wrap items-center justify-between gap-2">
								<span className="text-[11px] text-zinc-500">
									создан {new Date(k.created_at).toLocaleDateString("ru-RU")}
								</span>
								{!k.revoked_at && (
									<button
										type="button"
										className="inline-flex items-center gap-1 rounded-full px-2 py-1 text-xs text-rose-600 transition-colors hover:bg-rose-500/10 dark:text-rose-400"
										onClick={() => void revoke(k)}
									>
										<Trash2 className="size-3" />
										Отозвать
									</button>
								)}
							</div>
						</li>
					))}
				</ul>
			</section>
		</div>
	);

	const tabItems: SwipeTabItem[] = [
		{ id: "agent", title: "Агент", icon: Bot, content: agentTab },
		{ id: "contribute", title: "Сдать ключ", icon: KeyRound, content: contributeTab },
		{ id: "api", title: "Мой API", icon: Terminal, content: apiTab },
	];

	return (
		<div className="relative min-h-[100dvh] bg-zinc-50 text-zinc-950 dark:bg-zinc-950 dark:text-zinc-50">
			<div className="mx-auto flex h-[100dvh] max-w-md flex-col px-3 pt-[max(0.5rem,env(safe-area-inset-top))]">
				<header className="flex shrink-0 items-center justify-between gap-2 py-2">
					<div className="flex items-center gap-2">
						<Mascot className="size-9 rounded-xl object-contain" />
						<div className="leading-tight">
							<div className="text-base font-semibold tracking-tight">randamu</div>
							<div className="text-[11px] text-zinc-500">{user ? user.name || "аккаунт" : "AI-клиент"}</div>
						</div>
					</div>
					{phase === "ready" && (
						<button
							type="button"
							aria-label="Обновить вход"
							className="flex size-9 items-center justify-center rounded-full text-zinc-500 transition-colors hover:bg-zinc-100 hover:text-zinc-900 dark:text-zinc-400 dark:hover:bg-white/[0.06] dark:hover:text-zinc-100"
							onClick={() => {
								clearToken();
								setUser(null);
								setKeys([]);
								void loginWithTelegram();
							}}
						>
							<RotateCcw className="size-4" />
						</button>
					)}
				</header>

				<main className="min-h-0 flex-1">
					{phase === "booting" && (
						<div className="flex h-full flex-col items-center justify-center gap-4">
							<Mascot className="size-20 animate-pulse object-contain" />
							<p className="text-sm text-zinc-500">Вход через Telegram…</p>
						</div>
					)}

					{phase === "outside" && (
						<div className={`${cardCls} space-y-4`}>
							<div className="flex flex-col items-center gap-3 text-center">
								<Mascot className="size-20 object-contain" />
								<div className="space-y-1">
									<h2 className="text-lg font-semibold">Вход в randamu</h2>
									<p className="text-sm text-zinc-500">
										Войдите через Telegram или откройте приложение как миниапп из бота.
									</p>
								</div>
							</div>
							{authConfig?.telegram_login ? (
								<div ref={widgetRef} className="login-widget flex justify-center" />
							) : (
								<p className="text-center text-sm text-zinc-500">
									Вход через виджет не настроен: настройте домен приложения в BotFather (/setdomain) или откройте
									миниапп из бота.
								</p>
							)}
							{error && (
								<p className="text-center text-sm text-rose-500" role="alert">
									{error}
								</p>
							)}
						</div>
					)}

					{phase === "error" && (
						<div className={`${cardCls} flex flex-col items-center gap-4 text-center`}>
							<Mascot className="size-16 object-contain" />
							<div className="space-y-1">
								<h2 className="text-base font-semibold">Не удалось войти</h2>
								<p className="text-sm text-rose-500">{error || "Ошибка авторизации"}</p>
							</div>
							<button type="button" className={primaryBtn} onClick={() => void loginWithTelegram()}>
								<LogIn className="size-4" />
								Попробовать снова
							</button>
						</div>
					)}

					{phase === "ready" && (
						<SmoothTab
							value={tab}
							onValueChange={(value) => setTab(value as Tab)}
							items={tabItems}
							label="Разделы приложения"
							className="h-full"
							activeColor="bg-zinc-900 dark:bg-zinc-100"
							activeTextColor="text-white dark:text-zinc-900"
						/>
					)}
				</main>
			</div>
		</div>
	);
}
