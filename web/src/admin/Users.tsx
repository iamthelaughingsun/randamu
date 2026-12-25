import { useCallback, useEffect, useState, type FormEvent } from "react";
import { api } from "./api";
import { formatNumber, formatTime, shortID, type AppCtx } from "./ctx";
import type { ClientKey, ClientKeyLimits, ClientKeyUsage, User } from "./types";

const zeroLimits: ClientKeyLimits = { rpm: 0, rpd: 0, daily_tokens: 0, monthly_tokens: 0 };

export default function Users({ ctx }: { ctx: AppCtx }) {
	const [users, setUsers] = useState<User[]>([]);
	const [keys, setKeys] = useState<ClientKey[]>([]);
	const [userForm, setUserForm] = useState({ email: "", name: "" });
	const [keyForm, setKeyForm] = useState({ user_id: "", name: "", ...zeroLimits });
	const [createdKey, setCreatedKey] = useState("");
	const [editing, setEditing] = useState<ClientKey | null>(null);
	const [editLimits, setEditLimits] = useState<ClientKeyLimits>(zeroLimits);
	const [usage, setUsage] = useState<{ key: ClientKey; data: ClientKeyUsage } | null>(null);

	const load = useCallback(async () => {
		const [userList, keyList] = await Promise.all([
			ctx.wrap(() => api<User[]>("/users")),
			ctx.wrap(() => api<ClientKey[]>("/client-keys")),
		]);
		if (userList) {
			setUsers(userList);
			setKeyForm((f) => (f.user_id ? f : { ...f, user_id: userList[0]?.id ?? "" }));
		}
		if (keyList) {
			setKeys(keyList);
		}
	}, [ctx]);

	useEffect(() => {
		void load();
	}, [load]);

	async function createUser(e: FormEvent) {
		e.preventDefault();
		const user = await ctx.wrap(() =>
			api<User>("/users", { method: "POST", body: JSON.stringify(userForm) }),
		);
		if (user) {
			ctx.notify(`Пользователь ${user.email} создан`, "success");
			setUserForm({ email: "", name: "" });
			void load();
		}
	}

	async function createKey(e: FormEvent) {
		e.preventDefault();
		const created = await ctx.wrap(() =>
			api<ClientKey & { key: string }>(`/users/${keyForm.user_id}/client-keys`, {
				method: "POST",
				body: JSON.stringify({
					name: keyForm.name,
					rpm: keyForm.rpm,
					rpd: keyForm.rpd,
					daily_tokens: keyForm.daily_tokens,
					monthly_tokens: keyForm.monthly_tokens,
				}),
			}),
		);
		if (created) {
			setCreatedKey(created.key);
			setKeyForm({ ...keyForm, name: "", ...zeroLimits });
			void load();
		}
	}

	async function revoke(k: ClientKey) {
		if (!confirm(`Отозвать ключ ${k.name || k.prefix}?`)) {
			return;
		}
		await ctx.wrap(() => api<void>(`/client-keys/${k.id}`, { method: "DELETE" }));
		void load();
	}

	async function showUsage(k: ClientKey) {
		const data = await ctx.wrap(() => api<ClientKeyUsage>(`/client-keys/${k.id}/usage`));
		if (data) {
			setUsage({ key: k, data });
		}
	}

	function startEdit(k: ClientKey) {
		setEditing(k);
		setEditLimits({
			rpm: k.rpm,
			rpd: k.rpd,
			daily_tokens: k.daily_tokens,
			monthly_tokens: k.monthly_tokens,
		});
	}

	async function saveLimits(e: FormEvent) {
		e.preventDefault();
		if (!editing) {
			return;
		}
		const updated = await ctx.wrap(() =>
			api<ClientKey>(`/client-keys/${editing.id}`, {
				method: "PATCH",
				body: JSON.stringify(editLimits),
			}),
		);
		if (updated) {
			ctx.notify("Лимиты сохранены", "success");
			setEditing(null);
			void load();
		}
	}

	async function setRank(u: User, rank: string) {
		const result = await ctx.wrap(() =>
			api<{ id: string; rank: string }>(`/users/${u.id}`, {
				method: "PATCH",
				body: JSON.stringify({ rank }),
			}),
		);
		if (result) {
			ctx.notify(`Ранг ${u.email || u.name || shortID(u.id)}: ${rank}`, "success");
			void load();
		}
	}

	function userName(id: string): string {
		const u = users.find((item) => item.id === id);
		return u ? u.email : shortID(id);
	}

	return (
		<div className="space-y-4">
			<div className="grid gap-4 lg:grid-cols-2">
				<form className="card preset-filled-surface-100-900 space-y-3 p-4" onSubmit={createUser}>
					<h2 className="h4">Новый пользователь</h2>
					<label className="label">
						<span className="label-text">Email</span>
						<input
							className="input"
							type="email"
							required
							value={userForm.email}
							onChange={(e) => setUserForm({ ...userForm, email: e.target.value })}
						/>
					</label>
					<label className="label">
						<span className="label-text">Имя</span>
						<input
							className="input"
							value={userForm.name}
							onChange={(e) => setUserForm({ ...userForm, name: e.target.value })}
						/>
					</label>
					<footer className="flex justify-end">
						<button type="submit" className="btn preset-filled">
							Создать
						</button>
					</footer>
				</form>

				<form className="card preset-filled-surface-100-900 space-y-3 p-4" onSubmit={createKey}>
					<h2 className="h4">Новый клиентский ключ</h2>
					<div className="grid gap-3 sm:grid-cols-2">
						<label className="label">
							<span className="label-text">Пользователь</span>
							<select
								className="select"
								required
								value={keyForm.user_id}
								onChange={(e) => setKeyForm({ ...keyForm, user_id: e.target.value })}
							>
								<option value="" disabled>
									Выберите пользователя
								</option>
								{users.map((u) => (
									<option key={u.id} value={u.id}>
										{u.email}
									</option>
								))}
							</select>
						</label>
						<label className="label">
							<span className="label-text">Название</span>
							<input
								className="input"
								placeholder="laptop"
								value={keyForm.name}
								onChange={(e) => setKeyForm({ ...keyForm, name: e.target.value })}
							/>
						</label>
					</div>
					<div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
						<LimitInput
							label="RPM"
							value={keyForm.rpm}
							onChange={(rpm) => setKeyForm({ ...keyForm, rpm })}
						/>
						<LimitInput
							label="RPD"
							value={keyForm.rpd}
							onChange={(rpd) => setKeyForm({ ...keyForm, rpd })}
						/>
						<LimitInput
							label="Токены/день"
							value={keyForm.daily_tokens}
							onChange={(daily_tokens) => setKeyForm({ ...keyForm, daily_tokens })}
						/>
						<LimitInput
							label="Токены/месяц"
							value={keyForm.monthly_tokens}
							onChange={(monthly_tokens) => setKeyForm({ ...keyForm, monthly_tokens })}
						/>
					</div>
					<p className="text-xs opacity-60">0 означает «без лимита».</p>
					<footer className="flex justify-end">
						<button type="submit" className="btn preset-filled" disabled={!keyForm.user_id}>
							Создать ключ
						</button>
					</footer>
				</form>
			</div>

			{createdKey && (
				<div className="card preset-filled-success-500 space-y-2 p-4">
					<div className="flex items-center justify-between gap-2">
						<strong>Ключ создан — он показывается один раз</strong>
						<button
							type="button"
							className="btn btn-xs preset-tonal"
							onClick={() => {
								void navigator.clipboard?.writeText(createdKey);
								ctx.notify("Скопировано", "success");
							}}
						>
							Копировать
						</button>
					</div>
					<code className="code block break-all select-all">{createdKey}</code>
					<button type="button" className="btn btn-xs preset-tonal" onClick={() => setCreatedKey("")}>
						Скрыть
					</button>
				</div>
			)}

			{editing && (
				<form className="card preset-filled-surface-100-900 space-y-3 p-4" onSubmit={saveLimits}>
					<h2 className="h4">Лимиты ключа {editing.name || editing.prefix}</h2>
					<div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
						<LimitInput
							label="RPM"
							value={editLimits.rpm}
							onChange={(rpm) => setEditLimits({ ...editLimits, rpm })}
						/>
						<LimitInput
							label="RPD"
							value={editLimits.rpd}
							onChange={(rpd) => setEditLimits({ ...editLimits, rpd })}
						/>
						<LimitInput
							label="Токены/день"
							value={editLimits.daily_tokens}
							onChange={(daily_tokens) => setEditLimits({ ...editLimits, daily_tokens })}
						/>
						<LimitInput
							label="Токены/месяц"
							value={editLimits.monthly_tokens}
							onChange={(monthly_tokens) => setEditLimits({ ...editLimits, monthly_tokens })}
						/>
					</div>
					<footer className="flex justify-end gap-2">
						<button type="button" className="btn preset-tonal" onClick={() => setEditing(null)}>
							Отмена
						</button>
						<button type="submit" className="btn preset-filled">
							Сохранить
						</button>
					</footer>
				</form>
			)}

			{usage && (
				<div className="card preset-filled-surface-100-900 space-y-2 p-4">
					<div className="flex items-center justify-between">
						<h2 className="h4">Расход ключа {usage.key.name || usage.key.prefix}</h2>
						<button type="button" className="btn btn-xs preset-tonal" onClick={() => setUsage(null)}>
							Закрыть
						</button>
					</div>
					<div className="grid gap-3 sm:grid-cols-3">
						<Metric
							label="Запросов сегодня"
							value={`${formatNumber(usage.data.requests_today)} / ${usage.data.rpd || "∞"}`}
						/>
						<Metric
							label="Токенов сегодня"
							value={`${formatNumber(usage.data.tokens_today)} / ${
								usage.data.daily_tokens ? formatNumber(usage.data.daily_tokens) : "∞"
							}`}
						/>
						<Metric
							label="Токенов за месяц"
							value={`${formatNumber(usage.data.tokens_this_month)} / ${
								usage.data.monthly_tokens ? formatNumber(usage.data.monthly_tokens) : "∞"
							}`}
						/>
					</div>
				</div>
			)}

			<div className="card preset-filled-surface-100-900 table-wrap space-y-3 p-4">
				<div className="flex items-center justify-between">
					<h2 className="h4">Клиентские ключи</h2>
					<button type="button" className="btn btn-sm preset-tonal" onClick={() => void load()}>
						Обновить
					</button>
				</div>
				<table className="table table-zebra">
					<thead>
						<tr>
							<th>Название</th>
							<th>Пользователь</th>
							<th>Prefix</th>
							<th>Лимиты (rpm/rpd/день/месяц)</th>
							<th>Создан</th>
							<th>Статус</th>
							<th />
						</tr>
					</thead>
					<tbody>
						{keys.map((k) => (
							<tr key={k.id}>
								<td>{k.name || "—"}</td>
								<td>{userName(k.user_id)}</td>
								<td className="font-mono text-xs">{k.prefix}…</td>
								<td className="text-xs whitespace-nowrap">
									{k.rpm || "∞"} / {k.rpd || "∞"} / {k.daily_tokens ? formatNumber(k.daily_tokens) : "∞"} /{" "}
									{k.monthly_tokens ? formatNumber(k.monthly_tokens) : "∞"}
								</td>
								<td className="text-xs">{formatTime(k.created_at)}</td>
								<td>
									{k.revoked_at ? (
										<span className="badge preset-filled-error-500">revoked</span>
									) : (
										<span className="badge preset-filled-success-500">active</span>
									)}
								</td>
								<td className="space-x-1 text-right whitespace-nowrap">
									<button type="button" className="btn btn-xs preset-tonal" onClick={() => void showUsage(k)}>
										Расход
									</button>
									{!k.revoked_at && (
										<>
											<button type="button" className="btn btn-xs preset-tonal" onClick={() => startEdit(k)}>
												Лимиты
											</button>
											<button
												type="button"
												className="btn btn-xs preset-outlined-error-500"
												onClick={() => void revoke(k)}
											>
												Отозвать
											</button>
										</>
									)}
								</td>
							</tr>
						))}
						{keys.length === 0 && (
							<tr>
								<td colSpan={7} className="opacity-60">
									Ключей нет
								</td>
							</tr>
						)}
					</tbody>
				</table>
			</div>

			<div className="card preset-filled-surface-100-900 table-wrap space-y-3 p-4">
				<h2 className="h4">Пользователи</h2>
				<table className="table">
					<thead>
						<tr>
							<th>Email</th>
							<th>Имя</th>
							<th>Telegram</th>
							<th>Ранг</th>
							<th>ID</th>
							<th>Создан</th>
						</tr>
					</thead>
					<tbody>
						{users.map((u) => (
							<tr key={u.id}>
								<td>{u.email || "—"}</td>
								<td>{u.name || "—"}</td>
								<td className="font-mono text-xs">{u.telegram_id ?? "—"}</td>
								<td>
									<select
										className="select w-auto!"
										value={u.rank || "user"}
										onChange={(e) => void setRank(u, e.target.value)}
									>
										<option value="user">user (70% своих ключей)</option>
										<option value="premium">premium (безлимит)</option>
										<option value="admin">admin (безлимит)</option>
									</select>
								</td>
								<td className="font-mono text-xs">{shortID(u.id)}</td>
								<td className="text-xs">{formatTime(u.created_at)}</td>
							</tr>
						))}
						{users.length === 0 && (
							<tr>
								<td colSpan={6} className="opacity-60">
									Пользователей нет
								</td>
							</tr>
						)}
					</tbody>
				</table>
			</div>
		</div>
	);
}

function LimitInput({ label, value, onChange }: { label: string; value: number; onChange: (v: number) => void }) {
	return (
		<label className="label">
			<span className="label-text">{label}</span>
			<input
				className="input"
				type="number"
				min={0}
				value={value}
				onChange={(e) => onChange(Math.max(0, Number(e.target.value) || 0))}
			/>
		</label>
	);
}

function Metric({ label, value }: { label: string; value: string }) {
	return (
		<div className="rounded p-3 preset-tonal">
			<div className="text-xs opacity-60">{label}</div>
			<div className="text-lg font-semibold">{value}</div>
		</div>
	);
}
