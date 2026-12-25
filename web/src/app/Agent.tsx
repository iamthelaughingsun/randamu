import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import Mascot from "./Mascot";
import { agentApi, downloadAgentFile } from "./api";

interface Message {
	role: "user" | "assistant";
	text: string;
}

interface AgentFile {
	path: string;
	size: number;
	mtime: number;
}

function fmtSize(bytes: number): string {
	if (bytes < 1024) {
		return `${bytes} Б`;
	}
	if (bytes < 1024 * 1024) {
		return `${(bytes / 1024).toFixed(1)} КБ`;
	}
	return `${(bytes / 1024 / 1024).toFixed(1)} МБ`;
}

export default function Agent() {
	const [messages, setMessages] = useState<Message[]>([]);
	const [input, setInput] = useState("");
	const [busy, setBusy] = useState(false);
	const [error, setError] = useState("");
	const [files, setFiles] = useState<AgentFile[]>([]);
	const endRef = useRef<HTMLDivElement | null>(null);

	const loadFiles = useCallback(async () => {
		try {
			const list = await agentApi<AgentFile[]>("/files");
			setFiles(list);
		} catch {
			// Files are optional; chat errors are reported separately.
		}
	}, []);

	useEffect(() => {
		void loadFiles();
	}, [loadFiles]);

	useEffect(() => {
		endRef.current?.scrollIntoView({ block: "end" });
	}, [messages, busy]);

	async function send(e: FormEvent) {
		e.preventDefault();
		const text = input.trim();
		if (!text || busy) {
			return;
		}
		setError("");
		setInput("");
		setMessages((list) => [...list, { role: "user", text }]);
		setBusy(true);
		try {
			const resp = await agentApi<{ reply: string }>("/chat", {
				method: "POST",
				body: JSON.stringify({ message: text, conversation_id: "main" }),
			});
			setMessages((list) => [...list, { role: "assistant", text: resp.reply || "(пустой ответ)" }]);
			void loadFiles();
		} catch (err) {
			setError(err instanceof Error ? err.message : String(err));
		} finally {
			setBusy(false);
		}
	}

	async function reset() {
		if (!confirm("Очистить историю чата?")) {
			return;
		}
		try {
			await agentApi("/reset", { method: "POST", body: JSON.stringify({ conversation_id: "main" }) });
			setMessages([]);
			setError("");
		} catch (err) {
			setError(err instanceof Error ? err.message : String(err));
		}
	}

	async function download(path: string) {
		try {
			await downloadAgentFile(path);
		} catch (err) {
			setError(err instanceof Error ? err.message : String(err));
		}
	}

	return (
		<div className="space-y-4">
			<section className="chat-card card preset-filled-surface-100-900 flex flex-col gap-3 p-4">
				<div className="flex items-center justify-between gap-2">
					<div className="chat-heading"><div><h2 className="h4">Агент</h2><p>Чат и файлы</p></div></div>
					<button type="button" className="btn btn-sm preset-tonal" disabled={busy || messages.length === 0} onClick={() => void reset()}>
						Очистить чат
					</button>
				</div>

				<div className="chat-messages max-h-[55vh] min-h-40 space-y-3 overflow-y-auto pr-1" aria-live="polite" aria-label="Сообщения чата">
					{messages.length === 0 && (
						<div className="chat-welcome"><Mascot className="chat-mascot" /><h3>Чем помочь?</h3><p>Задайте вопрос или опишите задачу. Файлы, созданные агентом, появятся ниже.</p></div>
					)}
					{messages.map((m, i) => (
						<div
							key={i}
							aria-label={m.role === "user" ? "Вы" : "Агент"}
							className={`chat-message rounded-container max-w-[92%] p-3 text-sm whitespace-pre-wrap ${
								m.role === "user" ? "ml-auto preset-filled" : "preset-tonal"
							}`}
						>
							{m.text}
						</div>
					))}
					{busy && (
						<div className="rounded-container max-w-[92%] p-3 text-sm preset-tonal">
							<span className="opacity-60">Агент думает…</span>
						</div>
					)}
					<div ref={endRef} />
				</div>

				{error && <p className="text-sm text-error-500" role="alert">{error}</p>}

				<form className="chat-composer flex items-end gap-2" onSubmit={send}>
					<textarea
						className="textarea min-h-12 flex-1"
						rows={2}
						placeholder="Спросите что угодно..."
						aria-label="Сообщение агенту"
						value={input}
						onChange={(e) => setInput(e.target.value)}
						onKeyDown={(e) => {
							if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
								e.preventDefault();
								void send(e);
							}
						}}
					/>
					<button type="submit" className="btn preset-filled" disabled={busy || !input.trim()}>
						{busy ? "…" : "Отправить"}
					</button>
				</form>
				<p className="chat-hint">Enter — отправить · Shift + Enter — новая строка</p>
			</section>

			<section className="files-card card preset-filled-surface-100-900 space-y-3 p-4">
				<div className="flex items-center justify-between gap-2">
					<h2 className="h4">Файлы</h2>
					<button type="button" className="btn btn-sm preset-tonal" onClick={() => void loadFiles()}>
						Обновить
					</button>
				</div>
				{files.length === 0 ? (
					<p className="text-sm opacity-60">Пока пусто — попросите агента сделать документ или архив.</p>
				) : (
					<ul className="space-y-2">
						{files.map((f) => (
							<li
								key={f.path}
								className="rounded-container flex flex-wrap items-center justify-between gap-2 preset-tonal p-3"
							>
								<div className="min-w-0">
									<div className="truncate text-sm font-semibold">{f.path}</div>
									<div className="text-xs opacity-60">{fmtSize(f.size)}</div>
								</div>
								<button
									type="button"
									className="btn btn-xs preset-filled"
									onClick={() => void download(f.path)}
								>
									Скачать
								</button>
							</li>
						))}
					</ul>
				)}
			</section>
		</div>
	);
}
