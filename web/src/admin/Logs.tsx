import { useCallback, useEffect, useState } from "react";
import { api } from "./api";
import { formatTime, shortID, type AppCtx } from "./ctx";
import type { ClientKey, Provider, RequestLogEntry } from "./types";

const PAGE = 100;

export default function Logs({ ctx }: { ctx: AppCtx }) {
	const [entries, setEntries] = useState<RequestLogEntry[]>([]);
	const [providers, setProviders] = useState<Provider[]>([]);
	const [clientKeys, setClientKeys] = useState<ClientKey[]>([]);
	const [filters, setFilters] = useState({ provider_id: "", client_key_id: "", status: "" });
	const [loaded, setLoaded] = useState(false);

	useEffect(() => {
		void ctx.wrap(() => api<Provider[]>("/providers")).then((list) => list && setProviders(list));
		void ctx.wrap(() => api<ClientKey[]>("/client-keys")).then((list) => list && setClientKeys(list));
	}, [ctx]);

	const query = useCallback(
		(before?: number): string => {
			const params = new URLSearchParams();
			params.set("limit", String(PAGE));
			if (filters.provider_id) {
				params.set("provider_id", filters.provider_id);
			}
			if (filters.client_key_id) {
				params.set("client_key_id", filters.client_key_id);
			}
			if (filters.status.trim()) {
				params.set("status", filters.status.trim());
			}
			if (before) {
				params.set("before_id", String(before));
			}
			return params.toString();
		},
		[filters],
	);

	const load = useCallback(async () => {
		const result = await ctx.wrap(() => api<RequestLogEntry[]>(`/logs?${query()}`));
		if (result) {
			setEntries(result);
			setLoaded(true);
		}
	}, [ctx, query]);

	useEffect(() => {
		void load();
	}, [load]);

	async function loadMore() {
		const last = entries[entries.length - 1];
		if (!last) {
			return;
		}
		const more = await ctx.wrap(() => api<RequestLogEntry[]>(`/logs?${query(last.id)}`));
		if (more) {
			setEntries((list) => [...list, ...more]);
		}
	}

	function providerName(id?: string): string {
		if (!id) {
			return "—";
		}
		return providers.find((p) => p.id === id)?.name ?? shortID(id);
	}

	function clientKeyName(id?: string): string {
		if (!id) {
			return "—";
		}
		const k = clientKeys.find((item) => item.id === id);
		return k ? k.name || k.prefix : shortID(id);
	}

	return (
		<div className="space-y-4">
			<div className="card preset-filled-surface-100-900 flex flex-wrap items-end gap-3 p-4">
				<label className="label">
					<span className="label-text">Провайдер</span>
					<select
						className="select"
						value={filters.provider_id}
						onChange={(e) => setFilters({ ...filters, provider_id: e.target.value })}
					>
						<option value="">Все</option>
						{providers.map((p) => (
							<option key={p.id} value={p.id}>
								{p.name}
							</option>
						))}
					</select>
				</label>
				<label className="label">
					<span className="label-text">Клиентский ключ</span>
					<select
						className="select"
						value={filters.client_key_id}
						onChange={(e) => setFilters({ ...filters, client_key_id: e.target.value })}
					>
						<option value="">Все</option>
						{clientKeys.map((k) => (
							<option key={k.id} value={k.id}>
								{k.name || k.prefix}
							</option>
						))}
					</select>
				</label>
				<label className="label">
					<span className="label-text">HTTP статус</span>
					<input
						className="input w-28"
						type="number"
						min={100}
						max={599}
						placeholder="любой"
						value={filters.status}
						onChange={(e) => setFilters({ ...filters, status: e.target.value })}
					/>
				</label>
				<button type="button" className="btn preset-filled" onClick={() => void load()}>
					Показать
				</button>
			</div>

			<div className="card preset-filled-surface-100-900 table-wrap p-4">
				<table className="table table-zebra">
					<thead>
						<tr>
							<th>Время</th>
							<th>Статус</th>
							<th>Запрос</th>
							<th>Модель</th>
							<th>Провайдер</th>
							<th>Ключ</th>
							<th>Latency</th>
							<th>Токены</th>
							<th>Попытки</th>
							<th>Ошибка</th>
						</tr>
					</thead>
					<tbody>
						{entries.map((e) => (
							<tr key={e.id}>
								<td className="text-xs whitespace-nowrap">{formatTime(e.created_at)}</td>
								<td>
									<span
										className={`badge ${
											e.status_code >= 500
												? "preset-filled-error-500"
												: e.status_code >= 400
													? "preset-filled-warning-500"
													: "preset-filled-success-500"
										}`}
									>
										{e.status_code}
									</span>
								</td>
								<td className="max-w-xs truncate font-mono text-xs" title={`${e.method} ${e.path}`}>
									{e.method} {e.path}
								</td>
								<td className="text-xs">{e.model || "—"}</td>
								<td className="text-xs">{providerName(e.provider_id)}</td>
								<td className="text-xs">{clientKeyName(e.client_key_id)}</td>
								<td className="text-xs whitespace-nowrap">{e.latency_ms} ms</td>
								<td className="text-xs whitespace-nowrap">
									{e.prompt_tokens ?? "—"} / {e.total_tokens ?? "—"}
								</td>
								<td className="text-xs">{e.attempts}</td>
								<td className="max-w-xs truncate text-xs opacity-70" title={e.error}>
									{e.error || ""}
								</td>
							</tr>
						))}
						{loaded && entries.length === 0 && (
							<tr>
								<td colSpan={10} className="opacity-60">
									Записей нет
								</td>
							</tr>
						)}
					</tbody>
				</table>
				{entries.length > 0 && entries.length % PAGE === 0 && (
					<div className="mt-3 flex justify-center">
						<button type="button" className="btn btn-sm preset-tonal" onClick={() => void loadMore()}>
							Загрузить ещё
						</button>
					</div>
				)}
			</div>
		</div>
	);
}
