import { useCallback, useEffect, useRef, useState } from "react";
import { agentApi, ApiError } from "./api";

export interface Conversation {
	id: string;
	title: string;
	updated_at: number;
}
export interface Message {
	role: "user" | "assistant";
	text: string;
}
export interface AgentFile {
	path: string;
	size: number;
	mtime: number;
}
export interface Thread {
	id: string;
	messages: Message[];
	state: "ready" | "loading" | "sending" | "failed";
	error?: string;
}
const empty: Thread = { id: "", messages: [], state: "ready" };

export function useChats(user: string | undefined, refreshQuota: () => Promise<void>) {
	const [thread, setThread] = useState(empty);
	const [conversations, setConversations] = useState<Conversation[]>([]);
	const [model, setModel] = useState("");
	const [files, setFiles] = useState<AgentFile[]>([]);
	const [fileStatus, setFileStatus] = useState<"loading" | "ready" | "error">("loading");
	const [historyError, setHistoryError] = useState(false);
	const [quotaError, setQuotaError] = useState(false);
	const operation = useRef<AbortController | null>(null);
	const fileRequest = useRef<AbortController | null>(null);
	const historyRequest = useRef<AbortController | null>(null);

	const list = useCallback(async () => {
		historyRequest.current?.abort();
		const request = new AbortController();
		historyRequest.current = request;
		try {
			const result = await agentApi<{ conversations: Conversation[]; model: string }>("/conversations", { signal: request.signal });
			setConversations(result.conversations);
			setModel(result.model);
			setHistoryError(false);
		} catch {
			if (!request.signal.aborted) setHistoryError(true);
		}
	}, []);

	const loadFiles = useCallback(async () => {
		fileRequest.current?.abort();
		const request = new AbortController();
		fileRequest.current = request;
		setFileStatus("loading");
		try {
			const data = await agentApi<AgentFile[]>("/files", { signal: request.signal });
			setFiles(data.sort((a, b) => b.mtime - a.mtime));
			setFileStatus("ready");
		} catch {
			if (!request.signal.aborted) setFileStatus("error");
		}
	}, []);

	useEffect(() => {
		setThread(empty);
		setConversations([]);
		setModel("");
		setFiles([]);
		setHistoryError(false);
		setQuotaError(false);
		if (user) {
			void list();
			void loadFiles();
		}
		return () => {
			operation.current?.abort();
			operation.current = null;
			fileRequest.current?.abort();
			historyRequest.current?.abort();
		};
	}, [user, list, loadFiles]);

	async function open(id: string) {
		if (thread.state === "sending") return;
		operation.current?.abort();
		operation.current = null;
		if (!id) {
			setThread(empty);
			return;
		}
		const request = new AbortController();
		operation.current = request;
		setThread({ id, state: "loading", messages: [] });
		try {
			const { messages } = await agentApi<{ messages: Message[] }>(`/conversations/${encodeURIComponent(id)}`, { signal: request.signal });
			setThread({ id, messages, state: "ready" });
		} catch {
			if (!request.signal.aborted) setThread({ id, messages: [], state: "failed", error: "Не удалось загрузить диалог" });
		} finally {
			if (operation.current === request) operation.current = null;
		}
	}

	async function send(text: string) {
		if (!user || operation.current || !text.trim() || thread.state !== "ready") return;
		const id = thread.id || crypto.randomUUID();
		const request = new AbortController();
		operation.current = request;
		const retry = thread.error && thread.messages.at(-1)?.text === text;
		const messages: Message[] = retry ? thread.messages : [...thread.messages, { role: "user", text }];
		setThread({ id, messages, state: "sending" });
		try {
			const { reply } = await agentApi<{ reply: string }>("/chat", {
				method: "POST", body: JSON.stringify({ message: text, conversation_id: id }), signal: request.signal,
			});
			setThread({ id, messages: [...messages, { role: "assistant", text: reply }], state: "ready" });
		} catch (err) {
			if (operation.current !== request) return;
			const error = request.signal.aborted ? "Запрос остановлен" :
				err instanceof ApiError && err.status === 429 ? "Лимит запросов исчерпан. Попробуйте позже." :
				err instanceof ApiError && err.status === 403 ? "Для доступа к агенту нужен активный ключ." :
				"Не удалось получить ответ от агента. Попробуйте ещё раз.";
			setThread({ id, messages, state: "ready", error });
		} finally {
			if (operation.current === request) {
				operation.current = null;
				void list();
				void loadFiles();
				void refreshQuota().then(() => setQuotaError(false), () => setQuotaError(true));
			}
		}
	}

	async function remove(id: string) {
		await agentApi("/reset", { method: "POST", body: JSON.stringify({ conversation_id: id }) });
		historyRequest.current?.abort();
		setConversations(old => old.filter(c => c.id !== id));
		if (thread.id === id) void open("");
	}

	return { thread, conversations, model, files, fileStatus, historyError, quotaError, list, open, remove, send, loadFiles,
		stop: () => operation.current?.abort() };
}
