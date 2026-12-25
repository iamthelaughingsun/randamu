import { useCallback, useEffect, useRef, useState } from "react";
import { Download, FileText, RefreshCw, Trash2 } from "lucide-react";
import AIChat, { type ChatMessage, type ChatStatus } from "@/components/kokonutui/ai-chat";
import AISuggestions, { type Suggestion } from "@/components/kokonutui/ai-suggestions";
import { agentApi, downloadAgentFile } from "./api";

interface AgentFile {
	path: string;
	size: number;
	mtime: number;
}

const SUGGESTIONS: Suggestion[] = [
	{ text: "Сделай презентацию про космос в pptx" },
	{ text: "Собери PDF-отчёт с графиками" },
	{ text: "Напиши программу на Python и пришли zip" },
	{ text: "Сделай таблицу расходов в xlsx" },
];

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
	const [messages, setMessages] = useState<ChatMessage[]>([]);
	const [status, setStatus] = useState<ChatStatus>("ready");
	const [error, setError] = useState("");
	const [files, setFiles] = useState<AgentFile[]>([]);
	const abortRef = useRef<AbortController | null>(null);
	const busyRef = useRef(false);
	const seqRef = useRef(0);

	const nextId = useCallback(() => `m${++seqRef.current}`, []);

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

	const run = useCallback(
		async (text: string, appendUser = true) => {
			const prompt = text.trim();
			if (!prompt || busyRef.current) {
				return;
			}
			setError("");
			if (appendUser) {
				setMessages((list) => [...list, { id: nextId(), role: "user", text: prompt }]);
			}
			busyRef.current = true;
			setStatus("submitted");
			const ctrl = new AbortController();
			abortRef.current = ctrl;
			try {
				const resp = await agentApi<{ reply: string }>("/chat", {
					method: "POST",
					body: JSON.stringify({ message: prompt, conversation_id: "main" }),
					signal: ctrl.signal,
				});
				setMessages((list) => [...list, { id: nextId(), role: "assistant", text: resp.reply }]);
				setStatus("ready");
				void loadFiles();
			} catch (err) {
				if ((err as Error).name === "AbortError") {
					setStatus("ready");
					return;
				}
				setError(err instanceof Error ? err.message : String(err));
				setStatus("error");
			} finally {
				busyRef.current = false;
				abortRef.current = null;
			}
		},
		[loadFiles, nextId],
	);

	const stop = useCallback(() => {
		abortRef.current?.abort();
	}, []);

	const retry = useCallback(
		(id: string) => {
			const idx = messages.findIndex((m) => m.id === id && m.role === "assistant");
			if (idx <= 0) {
				return;
			}
			const previous = messages[idx - 1];
			if (previous.role !== "user") {
				return;
			}
			setMessages((list) => list.slice(0, idx));
			void run(previous.text, false);
		},
		[messages, run],
	);

	async function reset() {
		if (!confirm("Очистить историю чата?")) {
			return;
		}
		stop();
		try {
			await agentApi("/reset", { method: "POST", body: JSON.stringify({ conversation_id: "main" }) });
			setMessages([]);
			setError("");
			setStatus("ready");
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
		<div className="flex h-full min-h-0 flex-col">
			<div className="flex items-center justify-between gap-2 pb-2">
				<div className="flex items-center gap-2 text-sm font-medium text-zinc-900 dark:text-zinc-100">
					<span className="relative flex size-2" aria-hidden="true">
						<span className="absolute inline-flex size-full animate-ping rounded-full bg-emerald-400 opacity-60" />
						<span className="relative inline-flex size-2 rounded-full bg-emerald-500" />
					</span>
					Агент
					<span className="hidden text-xs font-normal text-zinc-500 sm:inline">готов помочь</span>
				</div>
				<button
					type="button"
					className="flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs text-zinc-500 transition-colors hover:bg-zinc-100 hover:text-zinc-900 disabled:pointer-events-none disabled:opacity-40 dark:text-zinc-400 dark:hover:bg-zinc-800 dark:hover:text-zinc-100"
					disabled={messages.length === 0}
					onClick={() => void reset()}
				>
					<Trash2 className="size-3.5" />
					Очистить
				</button>
			</div>

			{error && (
				<div
					role="alert"
					className="mb-2 rounded-xl border border-rose-500/25 bg-rose-500/10 px-3 py-2 text-xs text-rose-600 dark:text-rose-300"
				>
					{error}
				</div>
			)}

			<div className="min-h-0 flex-1 overflow-hidden">
				{messages.length === 0 ? (
					<AISuggestions
						suggestions={SUGGESTIONS}
						greeting="Чем помочь?"
						placeholder="Спросите что угодно…"
						onSend={(text) => void run(text)}
						className="min-h-full max-w-none justify-end"
					/>
				) : (
					<AIChat
						messages={messages}
						status={status}
						onSend={(text) => void run(text)}
						onStop={stop}
						onRetry={retry}
						placeholder="Спросите что угодно…"
						className="h-full max-w-none"
					/>
				)}
			</div>

			{files.length > 0 && (
				<div className="mt-2 max-h-32 shrink-0 space-y-1 overflow-y-auto rounded-xl border border-zinc-200 bg-zinc-50 p-2 dark:border-white/10 dark:bg-white/[0.03]">
					<div className="flex items-center justify-between px-1 text-[11px] uppercase tracking-wide text-zinc-500">
						<span>Файлы</span>
						<button type="button" aria-label="Обновить файлы" onClick={() => void loadFiles()}>
							<RefreshCw className="size-3" />
						</button>
					</div>
					{files.map((f) => (
						<div key={f.path} className="flex items-center justify-between gap-2 rounded-lg px-1.5 py-1 text-xs">
							<span className="flex min-w-0 items-center gap-1.5 text-zinc-700 dark:text-zinc-300">
								<FileText className="size-3.5 shrink-0" />
								<span className="truncate">{f.path}</span>
								<span className="shrink-0 text-zinc-400">{fmtSize(f.size)}</span>
							</span>
							<button
								type="button"
								className="shrink-0 rounded-full p-1 text-zinc-500 transition-colors hover:bg-zinc-200 hover:text-zinc-900 dark:hover:bg-zinc-800 dark:hover:text-zinc-100"
								aria-label={`Скачать ${f.path}`}
								onClick={() => void download(f.path)}
							>
								<Download className="size-3.5" />
							</button>
						</div>
					))}
				</div>
			)}
		</div>
	);
}
