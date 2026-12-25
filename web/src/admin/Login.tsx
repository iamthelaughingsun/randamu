import { useState, type FormEvent } from "react";
import { api, clearToken, saveToken } from "./api";

export default function Login({
	onLogin,
	telegramError,
	inTelegram,
}: {
	onLogin: (token: string) => void;
	telegramError?: string;
	inTelegram?: boolean;
}) {
	const [token, setToken] = useState("");
	const [error, setError] = useState("");
	const [busy, setBusy] = useState(false);

	async function submit(e: FormEvent) {
		e.preventDefault();
		const value = token.trim();
		if (!value) {
			return;
		}
		setBusy(true);
		setError("");
		saveToken(value);
		try {
			await api("/stats");
			onLogin(value);
		} catch (err) {
			clearToken();
			setError(err instanceof Error ? err.message : String(err));
		} finally {
			setBusy(false);
		}
	}

	return (
		<div className="flex min-h-screen items-center justify-center p-4">
			<form className="card preset-filled-surface-100-900 w-full max-w-md space-y-4 p-6" onSubmit={submit}>
				<header>
					<h1 className="h2">randamu</h1>
					<p className="opacity-60">Панель администратора</p>
				</header>
				{inTelegram && (
					<p className="text-sm opacity-70">Открыто в Telegram — вход выполняется автоматически.</p>
				)}
				{telegramError && <p className="text-sm text-error-500">{telegramError}</p>}
				<label className="label">
					<span className="label-text">Admin token</span>
					<input
						className="input"
						type="password"
						autoComplete="current-password"
						placeholder="RANDAMU_ADMIN_TOKEN"
						value={token}
						onChange={(e) => setToken(e.target.value)}
					/>
				</label>
				{error && <p className="text-sm text-error-500">{error}</p>}
				<button type="submit" className="btn w-full preset-filled" disabled={busy || !token.trim()}>
					{busy ? "Проверка…" : "Войти"}
				</button>
			</form>
		</div>
	);
}
