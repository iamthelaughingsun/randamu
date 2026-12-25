import { useCallback, useEffect, useState, type FormEvent } from "react";
import { api, getToken } from "./api";
import { formatNumber, formatTime, shortID, type AppCtx } from "./ctx";
import type { Provider, UpstreamKey, User } from "./types";

export default function UpstreamKeys({ ctx }: { ctx: AppCtx }) {
	const [keys, setKeys] = useState<UpstreamKey[]>([]);
	const [providers, setProviders] = useState<Provider[]>([]);
	const [users, setUsers] = useState<User[]>([]);
	const [filter, setFilter] = useState("");
	const [form, setForm] = useState({ provider_id: "", api_key: "", label: "" });
	const [busy, setBusy] = useState(false);
	const [importBusy, setImportBusy] = useState(false);
	const [exportBusy, setExportBusy] = useState(false);
	const [importFile, setImportFile] = useState<File | null>(null);
	type ImportResult = { imported: number; duplicates: number; failed: number; errors: { row?: number; message: string }[] };
	const [importResult, setImportResult] = useState<ImportResult | null>(null);

	const load = useCallback(async () => {
		const query = filter ? `?provider_id=${encodeURIComponent(filter)}` : "";
		const result = await ctx.wrap(() => api<UpstreamKey[]>(`/upstream-keys${query}`));
		if (result) {
			setKeys(result);
		}
	}, [ctx, filter]);

	useEffect(() => {
		void ctx.wrap(() => api<User[]>("/users")).then((list) => list && setUsers(list));
		void ctx.wrap(() => api<Provider[]>("/providers")).then((list) => {
			if (list) {
				setProviders(list);
				setForm((f) => (f.provider_id ? f : { ...f, provider_id: list[0]?.id ?? "" }));
			}
		});
	}, [ctx]);

	useEffect(() => {
		void load();
	}, [load]);

	async function create(e: FormEvent) {
		e.preventDefault();
		setBusy(true);
		const created = await ctx.wrap(() =>
			api<UpstreamKey>("/upstream-keys", {
				method: "POST",
				body: JSON.stringify(form),
			}),
		);
		setBusy(false);
		if (created) {
			ctx.notify("Ключ добавлен в пул", "success");
			setForm({ ...form, api_key: "", label: "" });
			void load();
		}
	}

	async function setStatus(k: UpstreamKey, action: "enable" | "disable") {
		const result = await ctx.wrap(() => api<{ status: string }>(`/upstream-keys/${k.id}/${action}`, { method: "POST" }));
		if (result) {
			void load();
		}
	}

	async function remove(k: UpstreamKey) {
		if (!confirm("Удалить ключ из пула?")) {
			return;
		}
		const result = await ctx.wrap(() => api<void>(`/upstream-keys/${k.id}`, { method: "DELETE" }));
		if (result === undefined) {
			void load();
		}
	}

	function providerName(id: string): string {
		return providers.find((p) => p.id === id)?.name ?? shortID(id);
	}

	async function exportCSV() {
		setExportBusy(true);
		try {
			const query = filter ? `?provider_id=${encodeURIComponent(filter)}` : "";
			const resp = await fetch(`/admin/v1/upstream-keys/export${query}`, {
				headers: { Authorization: `Bearer ${getToken()}` },
			});
			if (!resp.ok) {
				throw new Error(`HTTP ${resp.status}`);
			}
			const blob = await resp.blob();
			const url = URL.createObjectURL(blob);
			const a = document.createElement("a");
			a.href = url;
			a.download = `randamu-upstream-keys-${new Date().toISOString().slice(0, 19).replace(/[:T]/g, "-")}.csv`;
			document.body.appendChild(a);
			a.click();
			a.remove();
			URL.revokeObjectURL(url);
			ctx.notify("CSV выгружен — внутри открытые ключи, храните файл безопасно", "success");
		} catch (err) {
			ctx.notify(err instanceof Error ? err.message : String(err), "error");
		} finally {
			setExportBusy(false);
		}
	}

	async function importKeys(e: FormEvent) {
		e.preventDefault();
		if (!importFile) {
			return;
		}
		if (importFile.size > 1024 * 1024) {
			ctx.notify("Файл больше 1 МиБ", "error");
			return;
		}
		setImportBusy(true);
		setImportResult(null);
		try {
			const content = await importFile.text();
			const result = await ctx.wrap(() =>
				api<ImportResult>("/upstream-keys/import", {
					method: "POST",
					body: JSON.stringify({ format: "auto", provider_id: filter || form.provider_id || "", content }),
				}),
			);
			if (result) {
				setImportResult(result);
				ctx.notify(
					`Импорт: добавлено ${result.imported}, дубликатов ${result.duplicates}, ошибок ${result.failed}`,
					result.failed > 0 ? "error" : "success",
				);
				setImportFile(null);
				void load();
			}
		} catch (err) {
			ctx.notify(err instanceof Error ? err.message : String(err), "error");
		} finally {
			setImportBusy(false);
		}
	}

	function ownerName(id?: string): string {
		if (!id) {
			return "админ";
		}
		const u = users.find((item) => item.id === id);
		if (!u) {
			return shortID(id);
		}
		return u.name || u.email || (u.telegram_id ? `tg:${u.telegram_id}` : shortID(u.id));
	}

	return (
		<div className="space-y-4">
			<form className="card preset-filled-surface-100-900 space-y-4 p-4" onSubmit={create}>
				<h2 className="h4">Добавить ключ</h2>
				<div className="grid gap-4 md:grid-cols-3">
					<label className="label">
						<span className="label-text">Провайдер</span>
						<select
							className="select"
							required
							value={form.provider_id}
							onChange={(e) => setForm({ ...form, provider_id: e.target.value })}
						>
							<option value="" disabled>
								Выберите провайдера
							</option>
							{providers.map((p) => (
								<option key={p.id} value={p.id}>
									{p.name} ({p.kind})
								</option>
							))}
						</select>
					</label>
					<label className="label">
						<span className="label-text">API-ключ</span>
						<input
							className="input"
							type="password"
							required
							autoComplete="off"
							value={form.api_key}
							onChange={(e) => setForm({ ...form, api_key: e.target.value })}
						/>
					</label>
					<label className="label">
						<span className="label-text">Label</span>
						<input
							className="input"
							placeholder="team-key"
							value={form.label}
							onChange={(e) => setForm({ ...form, label: e.target.value })}
						/>
					</label>
				</div>
				<footer className="flex justify-end">
					<button type="submit" className="btn preset-filled" disabled={busy}>
						{busy ? "Добавление…" : "Добавить в пул"}
					</button>
				</footer>
			</form>

			<form className="card preset-filled-surface-100-900 space-y-4 p-4" onSubmit={importKeys}>
				<h2 className="h4">Импорт и экспорт</h2>
				<div className="flex flex-wrap items-end gap-3">
					<label className="label">
						<span className="label-text">Файл ключей (.txt, .csv, .json, .jsonl)</span>
						<input
							className="input"
							type="file"
							accept=".txt,.csv,.json,.jsonl,text/plain,text/csv,application/json"
							onChange={(e) => setImportFile(e.target.files?.[0] ?? null)}
						/>
					</label>
					<button type="submit" className="btn preset-filled" disabled={importBusy || !importFile}>
						{importBusy ? "Импортируем…" : "Импортировать"}
					</button>
					<button type="button" className="btn preset-tonal" disabled={exportBusy} onClick={() => void exportCSV()}>
						{exportBusy ? "Выгрузка…" : "Экспорт CSV"}
					</button>
				</div>
				<p className="text-xs opacity-70">
					Провайдер для TXT-импорта: выбранный в фильтре ниже, иначе — провайдер из формы добавления.
					Экспорт выгружает открытые ключи пула ({" "}
					<strong>включая секреты</strong>) с учётом фильтра по провайдеру — это резервная копия, храните файл
					безопасно.
				</p>
				{importResult && (
					<div className="rounded-container preset-tonal space-y-2 p-3 text-sm">
						<div>
							Добавлено: <strong>{importResult.imported}</strong>, дубликатов:{" "}
							<strong>{importResult.duplicates}</strong>, ошибок: <strong>{importResult.failed}</strong>
						</div>
						{importResult.errors.length > 0 && (
							<ul className="list-disc pl-5 text-xs opacity-80">
								{importResult.errors.slice(0, 20).map((err, i) => (
									<li key={i}>
										{err.row ? `строка ${err.row}: ` : ""}
										{err.message}
									</li>
								))}
							</ul>
						)}
					</div>
				)}
				<details className="text-sm">
					<summary className="cursor-pointer font-semibold">Форматы файлов</summary>
					<div className="mt-2 space-y-3 text-xs opacity-80">
						<p>
							<strong>TXT</strong> — по одному ключу в строке, комментарии начинаются с <code>#</code>. Провайдер
							берётся из поля выше (или из выбранного фильтра). Можно писать <code>provider:ключ</code>.
							<br />
							<code>gsk_…</code>
						</p>
						<p>
							<strong>CSV</strong> — первая строка обязательна (разделитель <code>,</code>, <code>;</code> или
							табуляция): <code>provider,api_key,label,daily_tokens</code>. В колонке provider — имя, kind или
							UUID провайдера; подходят также <code>provider_id</code> и <code>key</code>. Колонки label и
							daily_tokens необязательны. Файл, выгруженный экспортом, можно загрузить обратно.
							<br />
							<code>provider,api_key,label,daily_tokens</code>
							<br />
							<code>gemini,AIza…,мой ключ,5000</code>
						</p>
						<p>
							<strong>JSON / JSONL</strong> — массив объектов, объект <code>{"{"}"keys":[…{"}"}</code> или по
							одному объекту в строке. Поля: <code>provider_id</code> или <code>provider</code>,{" "}
							<code>api_key</code> (или <code>key</code>), необязательные <code>label</code>,{" "}
							<code>daily_tokens</code>.
							<br />
							<code>[{"{"}"provider":"groq","api_key":"gsk_…","label":"мой","daily_tokens":0{"}"}]</code>
						</p>
						<p>
							Формат определяется автоматически, если не выбран вручную. Дубликаты пропускаются, ключи шифруются,
							ошибки показываются с номером строки без содержимого ключа. Лимиты: файл до 1 МиБ, до 1000 ключей.
						</p>
					</div>
				</details>
			</form>

			<div className="card preset-filled-surface-100-900 table-wrap space-y-3 p-4">
				<div className="flex flex-wrap items-center justify-between gap-3">
					<h2 className="h4">Ключи пула</h2>
					<div className="flex items-center gap-2">
						<select className="select w-auto!" value={filter} onChange={(e) => setFilter(e.target.value)}>
							<option value="">Все провайдеры</option>
							{providers.map((p) => (
								<option key={p.id} value={p.id}>
									{p.name}
								</option>
							))}
						</select>
						<button type="button" className="btn btn-sm preset-tonal" onClick={() => void load()}>
							Обновить
						</button>
					</div>
				</div>
				<table className="table table-zebra">
					<thead>
						<tr>
							<th>Провайдер</th>
							<th>Владелец</th>
							<th>Label</th>
							<th>Fingerprint</th>
							<th>Статус</th>
							<th>Запросов</th>
							<th>Ошибок</th>
							<th>Cooldown до</th>
							<th>Последний раз</th>
							<th />
						</tr>
					</thead>
					<tbody>
						{keys.map((k) => (
							<tr key={k.id}>
								<td>{providerName(k.provider_id)}</td>
								<td>{ownerName(k.owner_user_id)}</td>
								<td>{k.label || "—"}</td>
								<td className="font-mono text-xs">{k.fingerprint.slice(0, 12)}…</td>
								<td>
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
									{k.last_error && (
										<div className="mt-1 max-w-xs truncate text-xs opacity-60" title={k.last_error}>
											{k.last_error}
										</div>
									)}
								</td>
								<td>{formatNumber(k.total_requests)}</td>
								<td>{k.consecutive_failures}</td>
								<td className="text-xs">{formatTime(k.cooldown_until)}</td>
								<td className="text-xs">{formatTime(k.last_used_at)}</td>
								<td className="space-x-1 text-right whitespace-nowrap">
									{k.status === "active" ? (
										<button type="button" className="btn btn-xs preset-tonal" onClick={() => void setStatus(k, "disable")}>
											Выключить
										</button>
									) : (
										<button type="button" className="btn btn-xs preset-filled" onClick={() => void setStatus(k, "enable")}>
											Включить
										</button>
									)}
									<button type="button" className="btn btn-xs preset-outlined-error-500" onClick={() => void remove(k)}>
										Удалить
									</button>
								</td>
							</tr>
						))}
						{keys.length === 0 && (
							<tr>
								<td colSpan={10} className="opacity-60">
									Ключей нет
								</td>
							</tr>
						)}
					</tbody>
				</table>
			</div>
		</div>
	);
}
