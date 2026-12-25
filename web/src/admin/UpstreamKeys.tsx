import { useCallback, useEffect, useState, type FormEvent } from "react";
import { api } from "./api";
import { formatNumber, formatTime, shortID, type AppCtx } from "./ctx";
import type { Provider, UpstreamKey, User } from "./types";

export default function UpstreamKeys({ ctx }: { ctx: AppCtx }) {
	const [keys, setKeys] = useState<UpstreamKey[]>([]);
	const [providers, setProviders] = useState<Provider[]>([]);
	const [users, setUsers] = useState<User[]>([]);
	const [filter, setFilter] = useState("");
	const [form, setForm] = useState({ provider_id: "", api_key: "", label: "" });
	const [busy, setBusy] = useState(false);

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
