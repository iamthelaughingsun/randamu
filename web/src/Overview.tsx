import { useCallback, useEffect, useState } from "react";
import { api } from "./api";
import { formatNumber, type AppCtx } from "./ctx";
import type { Stats } from "./types";

export default function Overview({ ctx }: { ctx: AppCtx }) {
	const [stats, setStats] = useState<Stats | null>(null);

	const load = useCallback(async () => {
		const result = await ctx.wrap(() => api<Stats>("/stats"));
		if (result) {
			setStats(result);
		}
	}, [ctx]);

	useEffect(() => {
		void load();
		const timer = setInterval(() => void load(), 10000);
		return () => clearInterval(timer);
	}, [load]);

	if (!stats) {
		return (
			<div className="card preset-filled-surface-100-900 p-4">
				<p className="opacity-60">Загрузка…</p>
			</div>
		);
	}

	const cards: [string, string][] = [
		["Пользователи", formatNumber(stats.users)],
		["Клиентские ключи", formatNumber(stats.client_keys)],
		["Провайдеры", formatNumber(stats.providers)],
		["Запросы за 24ч", formatNumber(stats.requests_last_24h)],
		["Ошибки за 24ч", formatNumber(stats.errors_last_24h)],
	];

	return (
		<div className="space-y-4">
			<div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
				{cards.map(([label, value]) => (
					<div key={label} className="card preset-filled-surface-100-900 p-4">
						<div className="text-sm opacity-60">{label}</div>
						<div className="text-3xl font-bold">{value}</div>
					</div>
				))}
			</div>

			<div className="card preset-filled-surface-100-900 flex flex-wrap items-center justify-between gap-4 p-4">
				<div className="space-y-2">
					<h2 className="h4">Пул ключей</h2>
					<div className="flex flex-wrap gap-2">
						<span className="badge preset-filled-success-500">active: {stats.pool.active}</span>
						<span className="badge preset-tonal">{stats.pool.disabled} disabled</span>
						<span className="badge preset-filled-error-500">invalid: {stats.pool.invalid}</span>
					</div>
				</div>
				<button type="button" className="btn btn-sm preset-tonal" onClick={() => void load()}>
					Обновить
				</button>
			</div>
		</div>
	);
}
