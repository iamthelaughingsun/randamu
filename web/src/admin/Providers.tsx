import { useCallback, useEffect, useState, type FormEvent } from "react";
import { Switch } from "@skeletonlabs/skeleton-react";
import { api } from "./api";
import { formatTime, shortID, type AppCtx } from "./ctx";
import type { Provider } from "./types";

const emptyForm = {
	name: "",
	kind: "openai",
	base_url: "",
	path_prefix: "",
	description: "",
	default_daily_tokens: 0,
};

export default function Providers({ ctx }: { ctx: AppCtx }) {
	const [providers, setProviders] = useState<Provider[]>([]);
	const [form, setForm] = useState(emptyForm);
	const [busy, setBusy] = useState(false);

	const load = useCallback(async () => {
		const result = await ctx.wrap(() => api<Provider[]>("/providers"));
		if (result) {
			setProviders(result);
		}
	}, [ctx]);

	useEffect(() => {
		void load();
	}, [load]);

	async function create(e: FormEvent) {
		e.preventDefault();
		setBusy(true);
		const created = await ctx.wrap(() =>
			api<Provider>("/providers", {
				method: "POST",
				body: JSON.stringify(form),
			}),
		);
		setBusy(false);
		if (created) {
			ctx.notify(`Провайдер ${created.name} создан`, "success");
			setForm(emptyForm);
			void load();
		}
	}

	async function toggle(p: Provider, enabled: boolean) {
		const updated = await ctx.wrap(() =>
			api<Provider>(`/providers/${p.id}`, {
				method: "PATCH",
				body: JSON.stringify({ enabled }),
			}),
		);
		if (updated) {
			setProviders((list) => list.map((item) => (item.id === updated.id ? updated : item)));
		}
	}

	async function remove(p: Provider) {
		if (!confirm(`Удалить провайдера ${p.name} вместе с его ключами?`)) {
			return;
		}
		const result = await ctx.wrap(() => api<void>(`/providers/${p.id}`, { method: "DELETE" }));
		if (result === undefined) {
			void load();
		}
	}

	return (
		<div className="space-y-4">
			<form className="card preset-filled-surface-100-900 space-y-4 p-4" onSubmit={create}>
				<h2 className="h4">Новый провайдер</h2>
				<div className="grid gap-4 md:grid-cols-2">
					<label className="label">
						<span className="label-text">Имя (для /openai/&lt;name&gt;/...)</span>
						<input
							className="input"
							required
							value={form.name}
							onChange={(e) => setForm({ ...form, name: e.target.value })}
						/>
					</label>
					<label className="label">
						<span className="label-text">Протокол</span>
						<select
							className="select"
							value={form.kind}
							onChange={(e) => setForm({ ...form, kind: e.target.value })}
						>
							<option value="openai">openai (OpenAI-compatible)</option>
							<option value="gemini">gemini (native)</option>
						</select>
					</label>
					<label className="label">
						<span className="label-text">Base URL</span>
						<input
							className="input"
							required
							placeholder="https://api.groq.com"
							value={form.base_url}
							onChange={(e) => setForm({ ...form, base_url: e.target.value })}
						/>
					</label>
					<label className="label">
						<span className="label-text">Path prefix</span>
						<input
							className="input"
							placeholder="/openai/v1"
							value={form.path_prefix}
							onChange={(e) => setForm({ ...form, path_prefix: e.target.value })}
						/>
					</label>
					<label className="label">
						<span className="label-text">Токенов/сутки на ключ (0 = без лимита)</span>
						<input
							className="input"
							type="number"
							min={0}
							value={form.default_daily_tokens}
							onChange={(e) =>
								setForm({ ...form, default_daily_tokens: Math.max(0, Number(e.target.value) || 0) })
							}
						/>
					</label>
					<label className="label md:col-span-2">
						<span className="label-text">Описание</span>
						<input
							className="input"
							value={form.description}
							onChange={(e) => setForm({ ...form, description: e.target.value })}
						/>
					</label>
				</div>
				<footer className="flex justify-end">
					<button type="submit" className="btn preset-filled" disabled={busy}>
						{busy ? "Создание…" : "Создать провайдера"}
					</button>
				</footer>
			</form>

			<div className="card preset-filled-surface-100-900 table-wrap p-4">
				<div className="mb-3 flex items-center justify-between">
					<h2 className="h4">Провайдеры</h2>
					<button type="button" className="btn btn-sm preset-tonal" onClick={() => void load()}>
						Обновить
					</button>
				</div>
				<table className="table table-zebra">
					<thead>
						<tr>
							<th>Имя</th>
							<th>Тип</th>
							<th>Base URL</th>
							<th>Prefix</th>
							<th>Токенов/сутки</th>
							<th>Включён</th>
							<th>Создан</th>
							<th />
						</tr>
					</thead>
					<tbody>
						{providers.map((p) => (
							<tr key={p.id}>
								<td>
									<div className="font-semibold">{p.name}</div>
									<div className="text-xs opacity-50">{shortID(p.id)}</div>
								</td>
								<td>
									<span className="badge preset-tonal">{p.kind}</span>
								</td>
								<td className="max-w-xs! truncate">{p.base_url}</td>
								<td>{p.path_prefix || "—"}</td>
								<td>{p.default_daily_tokens ? p.default_daily_tokens.toLocaleString("ru-RU") : "∞"}</td>
								<td>
									<Switch checked={p.enabled} onCheckedChange={(d) => void toggle(p, d.checked)}>
										<Switch.Control>
											<Switch.Thumb />
										</Switch.Control>
										<Switch.HiddenInput />
									</Switch>
								</td>
								<td className="text-sm opacity-70">{formatTime(p.created_at)}</td>
								<td className="text-right">
									<button type="button" className="btn btn-xs preset-outlined-error-500" onClick={() => void remove(p)}>
										Удалить
									</button>
								</td>
							</tr>
						))}
						{providers.length === 0 && (
							<tr>
								<td colSpan={8} className="opacity-60">
									Провайдеров нет
								</td>
							</tr>
						)}
					</tbody>
				</table>
			</div>
		</div>
	);
}
