import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import {
	ArrowLeft, ArrowRight, Check, ChevronRight, Copy, Cpu, KeyRound, LockKeyhole,
	MessageSquare, Plus, RotateCw, Sparkles, Terminal, Trash2, Upload,
} from "lucide-react";
import { api, ApiError } from "./api";
import { Avatar, Reward, useHero } from "./HeroState";
import { ProviderGuide } from "./ProviderGuide";
import type { ClientKey, Entitlement, Provider, UpstreamKey } from "./types";
import "./account.css";

type AccountProps = {
	entitlement: Entitlement;
	providers: Provider[];
	upstreamKeys: UpstreamKey[];
	keys: ClientKey[];
	reload: () => Promise<void>;
	openChat: () => void;
};

const API_BASE = "https://api.randamu.crssr.ru";
const numberFormat = new Intl.NumberFormat("ru-RU");
const fmt = numberFormat.format;
const keyStatus = { active: "Активен", invalid: "Недействителен", disabled: "Отключён", revoked: "Отозван" };

function errorText(error: unknown) {
	if (!(error instanceof ApiError)) return "Не удалось связаться с сервером. Проверьте подключение.";
	if (error.status === 401) return "Сессия истекла. Войдите заново.";
	if (error.status === 409) return "Этот ключ уже есть в пуле.";
	if (error.status === 429) return "Слишком много запросов. Попробуйте чуть позже.";
	if (error.message === "valid email is required") return "Проверьте адрес электронной почты.";
	if (error.message === "provider is disabled" || error.message === "provider not found") {
		return "Этот провайдер больше недоступен. Выберите другого.";
	}
	if (error.message === "key check failed: upstream rejected the key") return "Провайдер отклонил ключ. Проверьте его и повторите попытку.";
	if (error.message.startsWith("key check failed:")) return "Не удалось проверить ключ у провайдера. Попробуйте позже.";
	if (error.status === 404) return "Ключ не найден. Обновите список.";
	return "Не удалось выполнить операцию. Попробуйте ещё раз.";
}

type KeyActions = {
	pending: string;
	confirming: string;
	setConfirming: (id: string) => void;
	run: (source: string, mutate?: () => Promise<void>) => Promise<void>;
	feedback: (source: string) => ReactNode;
	clearError: () => void;
};

// A refresh can fail after a successful mutation. Never repeat the mutation to retry it.
function useKeyActions(reload: AccountProps["reload"]): KeyActions {
	const [pending, setPending] = useState("");
	const [failure, setFailure] = useState<{ source: string; message: string; refresh: boolean } | null>(null);
	const [confirming, setConfirming] = useState("");

	async function run(source: string, mutate?: () => Promise<void>) {
		setPending(source);
		setFailure(null);
		try {
			await mutate?.();
			setConfirming("");
			try {
				await reload();
			} catch {
				setFailure({ source, message: "Изменения сохранены, но данные не обновились.", refresh: true });
			}
		} catch (error) {
			setFailure({ source, message: errorText(error), refresh: error instanceof ApiError && error.status === 404 });
		} finally {
			setPending("");
		}
	}

	function feedback(source: string) {
		if (failure?.source !== source) return null;
		return (
			<div className="ac-error" role="alert">
				{failure.message}
				{failure.refresh && (
					<button className="ac-btn" type="button" onClick={() => void run(source)}>
						<RotateCw size={15} /> Обновить
					</button>
				)}
			</div>
		);
	}

	return { run, pending, confirming, setConfirming, feedback, clearError: () => setFailure(null) };
}

function RemoveKey({ id, upstream = false, actions, onRemoved }: {
	id: string;
	upstream?: boolean;
	actions: KeyActions;
	onRemoved: () => void;
}) {
	const label = upstream ? "Убрать" : "Отозвать";
	const open = actions.confirming === id;
	const busy = Boolean(actions.pending);
	function confirm(value: boolean) {
		actions.clearError();
		actions.setConfirming(value ? id : "");
	}
	function remove() {
		void actions.run(id, async () => {
			await api<void>(`/${upstream ? "upstream" : "client"}-keys/${id}`, { method: "DELETE" });
			onRemoved();
		});
	}
	return (
		<div className="ac-remove">
			{open ? (
				<div className="ac-row" role="group" aria-label="Подтверждение удаления">
					<span>{upstream ? "Убрать ключ из пула?" : "Отозвать ключ навсегда?"}</span>
					<button type="button" className="ac-btn" autoFocus disabled={busy} onClick={() => confirm(false)}>Отмена</button>
					<button type="button" className="ac-btn ac-danger" disabled={busy} onClick={remove}>
						{actions.pending === id ? "Подождите…" : `Да, ${label.toLowerCase()}`}
					</button>
				</div>
			) : (
				<button type="button" className="ac-quiet ac-danger" disabled={busy} onClick={() => confirm(true)}>
					<Trash2 size={15} /> {label}
				</button>
			)}
			{actions.feedback(id)}
		</div>
	);
}

function KeyIdentity({ name, prefix, status }: { name: string; prefix: string; status: keyof typeof keyStatus }) {
	return (
		<div className="ac-row ac-between">
			<div className="ac-row ac-identity">
				<strong>{name || "Без названия"}</strong>
				<code>{prefix}…</code>
			</div>
			<span className={`ac-state ac-${status}`}>{keyStatus[status]}</span>
		</div>
	);
}

function Quota({ entitlement }: Pick<AccountProps, "entitlement">) {
	const { unlimited, contributed_keys, entitlement_today, remaining_today, used_today } = entitlement;
	const share = "Вам доступно 70% суточного лимита активных ключей. Остальные 30% идут в общий пул.";
	if (unlimited || !contributed_keys) {
		return (
			<section className="ac-card ac-intro">
				<Avatar size={64} portrait={false} />
				<div>
					<h3>{unlimited ? "Безлимитный доступ" : "Откройте чат и API"}</h3>
					<p>{unlimited ? "У вас нет суточного лимита токенов. Вы можете поделиться ключом с сообществом." : `Добавьте ключ провайдера. ${share}`}</p>
				</div>
			</section>
		);
	}
	const percent = entitlement_today ? Math.max(0, Math.min(100, Math.round(remaining_today * 100 / entitlement_today))) : 0;
	return (
		<section className="ac-card ac-stack">
			<div className="ac-between ac-row">
				<h3>Осталось сегодня</h3>
				<span className="ac-mono">Активных ключей: {fmt(contributed_keys)}</span>
			</div>
			<div className="ac-balance"><strong>{fmt(remaining_today)}</strong> из {fmt(entitlement_today)} токенов</div>
			<div className="ac-meter" role="meter" aria-label="Остаток токенов" aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent}>
				{Array.from({ length: 30 }, (_, i) => <span key={i} className={i < Math.round(percent * 0.3) ? "ac-filled" : undefined} />)}
			</div>
			<div className="ac-row ac-between ac-mono">
				<span>Использовано: {fmt(used_today)}</span>
				<span>{percent}% осталось</span>
			</div>
			<p>{share}</p>
		</section>
	);
}

export function Contribution({ entitlement, providers, upstreamKeys, reload, openChat }: AccountProps) {
	const [providerId, setProviderId] = useState("");
	const [addedId, setAddedId] = useState("");
	const keyField = useRef<HTMLInputElement>(null);
	const { level } = useHero();
	const [previous, setPrevious] = useState(level);
	const provider = providers.find(p => p.id === providerId);
	const step = addedId ? 3 : provider ? 2 : 1;
	const actions = useKeyActions(reload);
	const busy = Boolean(actions.pending);
	const rank = entitlement.rank === "premium" ? "Premium" : entitlement.rank === "admin" ? "Админ" : "Участник";

	function chooseProvider(id: string) {
		actions.clearError();
		actions.setConfirming("");
		setProviderId(id);
		setAddedId("");
	}

	function contribute(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		const fields = new FormData(event.currentTarget);
		void actions.run("add", async () => {
			const created = await api<UpstreamKey>("/upstream-keys", {
				method: "POST",
				body: JSON.stringify({ provider_id: providerId, ...Object.fromEntries(fields) }),
			});
			setProviderId("");
			setPrevious(level);
			setAddedId(created.id);
		});
	}

	return (
		<div className="ac-panel">
			<header className="ac-row ac-between">
				<h2>Мой вклад</h2>
				<span className="ac-rank">{rank}</span>
			</header>
			<Quota entitlement={entitlement} />
			<section className="ac-card ac-wizard">
				<ol className="ac-steps" aria-label={`Шаг ${step} из 3`}>
					{["Провайдер", "Данные", "Готово"].map((label, index) => (
						<li key={label} aria-current={step === index + 1 ? "step" : undefined}>
							{step > index + 1 ? <Check size={16} /> : <span>0{index + 1}</span>}
							{label}
						</li>
					))}
				</ol>
				<div className="ac-stack" aria-live="polite">
					{step === 1 && (
						<>
							<h3>Выберите провайдера</h3>
							{providers.length ? (
								<div className="ac-providers">
									{providers.map(p => (
										<button key={p.id} type="button" disabled={busy} onClick={() => chooseProvider(p.id)}>
											{p.kind === "gemini" ? <Sparkles size={22} /> : <Cpu size={22} />}
											<span>
												<strong>{p.name}</strong>
												<small>{p.description && p.description !== p.name ? p.description : p.kind === "gemini" ? "Gemini API" : "OpenAI-совместимый API"}</small>
											</span>
											<ChevronRight size={18} />
										</button>
									))}
								</div>
							) : <p>Пока нет доступных провайдеров. Попробуйте позже.</p>}
						</>
					)}
					{step === 2 && provider && (
						<form key={provider.id} className="ac-stack" onSubmit={contribute}>
							<div className="ac-row ac-between">
								<h3>Ключ {provider.name}</h3>
								<button type="button" className="ac-quiet" disabled={busy} onClick={() => chooseProvider("")}>
									<ArrowLeft size={15} /> Сменить провайдера
								</button>
							</div>
							<ProviderGuide providerId={provider.id} onFinish={() => keyField.current?.focus()} />
							<label>API-ключ
								<input ref={keyField} type="password" name="api_key" placeholder="Вставьте ключ провайдера" autoComplete="off" required pattern=".*\S.*" disabled={busy} />
							</label>
							<div className="ac-fields">
								<label>Электронная почта у провайдера
									<input type="email" name="email" autoComplete="email" placeholder="you@example.com" required maxLength={254} disabled={busy} />
								</label>
								<label>Описание (необязательно)
									<input name="label" placeholder="Например, личный" maxLength={100} disabled={busy} />
								</label>
							</div>
							<p className="ac-warning">Ключ будет обслуживать запросы других участников за счёт вашей квоты. Проверьте условия провайдера и лимиты расходов. Передавайте ключ только с разрешения владельца проекта.</p>
							<p className="ac-note"><LockKeyhole size={16} />После проверки мы зашифруем ключ и добавим его в общий пул. Ключ можно убрать, но нельзя посмотреть повторно.</p>
							<button className="ac-btn ac-primary" type="submit" disabled={busy}>
								<Upload size={16} />{actions.pending === "add" ? "Проверяем ключ…" : "Сдать ключ"}
							</button>
						</form>
					)}
					{step === 3 && (
						<div className="ac-success">
							<Reward previous={previous} />
							<h3>Ключ добавлен в общий пул</h3>
							<p>Спасибо за ваш вклад!</p>
							<div className="ac-row">
								{(entitlement.unlimited || entitlement.contributed_keys > 0) && (
									<button type="button" className="ac-btn ac-primary" onClick={openChat}><MessageSquare size={16} /> Перейти в чат</button>
								)}
								<button type="button" className="ac-btn" onClick={() => chooseProvider("")} disabled={busy}><Plus size={16} /> Добавить ещё</button>
							</div>
						</div>
					)}
					{actions.feedback("add")}
				</div>
			</section>
			{upstreamKeys.length > 0 && (
				<section className="ac-card ac-list">
					<h3>Мои ключи в пуле <span className="ac-count">{upstreamKeys.length}</span></h3>
					<ul>
						{upstreamKeys.map(k => (
							<li key={k.id}>
								<KeyIdentity name={k.provider_name} prefix={k.fingerprint.slice(0, 12)} status={k.status} />
								<dl className="ac-key-details">
									<dt>Почта</dt><dd>{k.email || "Не указана"}</dd>
									{k.label && <><dt>Описание</dt><dd>{k.label}</dd></>}
								</dl>
								<div className="ac-row ac-between">
									<span className="ac-mono">Сегодня: {fmt(k.tokens_today)} / {k.capacity_today ? fmt(k.capacity_today) : "∞"} токенов</span>
									<RemoveKey upstream id={k.id} actions={actions} onRemoved={() => { if (addedId === k.id) setAddedId(""); }} />
								</div>
							</li>
						))}
					</ul>
				</section>
			)}
		</div>
	);
}

function CopyButton({ value, label }: { value: string; label: string }) {
	const [status, setStatus] = useState<"idle" | "done" | "failed">("idle");
	const timer = useRef<number | undefined>(undefined);
	useEffect(() => () => window.clearTimeout(timer.current), []);
	async function copy() {
		try {
			await navigator.clipboard.writeText(value);
			setStatus("done");
		} catch {
			setStatus("failed");
		}
		window.clearTimeout(timer.current);
		timer.current = window.setTimeout(() => setStatus("idle"), 2500);
	}
	return (
		<button type="button" className="ac-quiet" onClick={copy} aria-live="polite">
			{status === "done" ? <Check size={15} /> : <Copy size={15} />}
			{status === "done" ? "Скопировано" : status === "failed" ? "Скопируйте вручную" : label}
		</button>
	);
}

function Connection({ providers }: Pick<AccountProps, "providers">) {
	const hasGemini = providers.some(p => p.kind === "gemini");
	const [kind, setKind] = useState<Provider["kind"]>(hasGemini || !providers.length ? "gemini" : "openai");
	const [providerId, setProviderId] = useState("");
	const openAI = providers.filter(p => p.kind === "openai");
	const provider = openAI.find(p => p.id === providerId) ?? openAI[0];
	const gemini = kind === "gemini";
	const available = gemini ? hasGemini : Boolean(provider);
	const url = gemini ? API_BASE : `${API_BASE}/openai/${provider ? encodeURIComponent(provider.name) : "<provider>"}`;
	const example = gemini
		? `curl "${url}/v1beta/models/$MODEL:generateContent" \\
  -H "x-goog-api-key: $RANDAMU_API_KEY" \\
  -H "Content-Type: application/json" \\
  -d '{"contents":[{"parts":[{"text":"Привет"}]}]}'`
		: `curl "${url}/chat/completions" \\
  -H "Authorization: Bearer $RANDAMU_API_KEY" \\
  -H "Content-Type: application/json" \\
  -d @- <<JSON
{"model":"$MODEL","messages":[{"role":"user","content":"Привет"}]}
JSON`;
	return (
		<section className="ac-card ac-stack">
			<div className="ac-row ac-between">
				<h3><Terminal size={18} /> Подключение</h3>
				<div className="ac-switch" role="group" aria-label="Формат API">
					<button type="button" aria-pressed={gemini} onClick={() => setKind("gemini")}>Gemini</button>
					<button type="button" aria-pressed={!gemini} onClick={() => setKind("openai")}>OpenAI</button>
				</div>
			</div>
			{!gemini && openAI.length > 1 && (
				<label>Провайдер
					<select value={provider.id} onChange={event => setProviderId(event.target.value)}>
						{openAI.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}
					</select>
				</label>
			)}
			{!available && <p className="ac-warning">Пока нет доступных провайдеров для этого формата.</p>}
			<div className="ac-row ac-between ac-url">
				<div><span className="ac-mono">Базовый URL</span><code>{url}</code></div>
				<CopyButton key={url} value={url} label="Копировать URL" />
			</div>
			<p>Укажите ключ randamu в переменной <code>RANDAMU_API_KEY</code>, а название модели провайдера — в <code>MODEL</code>.</p>
			<div className="ac-terminal">
				<div className="ac-row ac-between"><span className="ac-mono">cURL</span><CopyButton key={url} value={example} label="Копировать" /></div>
				<pre tabIndex={0}><code>{example}</code></pre>
			</div>
		</section>
	);
}

export function MyAPI({ keys, providers, reload, entitlement }: AccountProps) {
	const [created, setCreated] = useState<{ id: string; key: string } | null>(null);
	const actions = useKeyActions(reload);

	function create(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		const name = new FormData(event.currentTarget).get("name");
		void actions.run("create", async () => {
			const result = await api<{ id: string; key: string }>("/client-keys", {
				method: "POST", body: JSON.stringify({ name }),
			});
			setCreated(result);
		});
	}

	return (
		<div className="ac-panel">
			<header><h2>Мой API</h2></header>
			<section className="ac-card ac-stack">
				<h3><KeyRound size={18} /> Ключи randamu</h3>
				{!entitlement.unlimited && entitlement.contributed_keys === 0 && (
					<p className="ac-warning">Создать ключ можно сейчас. Для запросов к API добавьте ключ провайдера в общий пул.</p>
				)}
				{created ? (
					<div className="ac-secret ac-stack">
						<strong role="status">Сохраните ключ — он показывается только один раз</strong>
						<code>{created.key}</code>
						<div className="ac-row ac-between">
							<CopyButton value={created.key} label="Копировать ключ" />
							<button type="button" className="ac-btn" onClick={() => setCreated(null)}>Скрыть <ArrowRight size={15} /></button>
						</div>
					</div>
				) : (
					<form className="ac-row ac-create" onSubmit={create}>
						<label>Название ключа (необязательно)
							<input name="name" maxLength={100} placeholder="Например, ноутбук" autoComplete="off" disabled={Boolean(actions.pending)} />
						</label>
						<button type="submit" className="ac-btn ac-primary" disabled={Boolean(actions.pending)}>
							<Plus size={17} /> {actions.pending === "create" ? "Создаём…" : "Создать ключ"}
						</button>
					</form>
				)}
				{actions.feedback("create")}
				{keys.length === 0 && !created && <p>Создайте первый ключ для подключения своих приложений.</p>}
				{keys.length > 0 && (
					<ul>
						{keys.map(k => (
							<li key={k.id}>
								<KeyIdentity name={k.name} prefix={k.prefix} status={k.revoked_at ? "revoked" : "active"} />
								<div className="ac-usage">
									<div>Запросов сегодня <strong>{fmt(k.requests_today)}</strong></div>
									<div>Токенов сегодня <strong>{fmt(k.tokens_today)}</strong></div>
									<div>Токенов за месяц <strong>{fmt(k.tokens_this_month)}</strong></div>
								</div>
								<div className="ac-row ac-between">
									<span className="ac-mono">Создан {new Date(k.created_at).toLocaleDateString("ru-RU")}</span>
									{!k.revoked_at && <RemoveKey id={k.id} actions={actions} onRemoved={() => { if (created?.id === k.id) setCreated(null); }} />}
								</div>
							</li>
						))}
					</ul>
				)}
			</section>
			<Connection providers={providers} />
		</div>
	);
}
