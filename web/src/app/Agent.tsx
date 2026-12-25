import { lazy, Suspense, useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { ArrowDown, ArrowUp, Check, Paperclip, SlidersHorizontal, Square, X } from "lucide-react";
import Mascot from "./Mascot";
import Pixel from "./Pixel";
import Scene from "./Scene";
import { Menu } from "./Windows";
import type { Theme } from "./landscape";
import type { AgentFile, Thread } from "./useChats";
import "./chat.css";

const Reply = lazy(() => import("./Reply"));
const suggestions = [
	["slides", "Презентация", "Подготовь презентацию в PPTX на 8 слайдов с иллюстрациями на тему: "],
	["code", "Написать код", "Напиши программу на Python, проверь её и пришли ZIP с исходниками. Задача: "],
	["report", "PDF-отчёт", "Собери PDF-отчёт с графиками и краткими выводами. Вот данные: "],
	["sheet", "Таблица", "Сделай таблицу в XLSX с формулами и итоговой диаграммой для учёта "],
] as const;
const styles = [
	["Стиль ответа", ""], ["Кратко", "Ответь кратко, только суть."],
	["Подробно", "Разбери задачу подробно, по шагам и с примерами."],
	["Простыми словами", "Объясни простыми словами, как для новичка."],
];
const limit = 8000;

interface AgentProps {
	visible: boolean;
	theme: Theme;
	editor: RefObject<HTMLTextAreaElement | null>;
	unlock?: () => void;
	thread: Thread;
	model: string;
	files: AgentFile[];
	openFiles: () => void;
	enter: boolean;
	locked: boolean;
	reload: () => void;
	send: (text: string) => void;
	stop: () => void;
}

export default function Agent({ visible, theme, editor, unlock, thread, model, files, openFiles, enter, locked, reload, send, stop }: AgentProps) {
	const [draft, setDraft] = useState("");
	const { messages, state, error } = thread;
	const fresh = !messages.length && state === "ready";
	const busy = state === "sending";
	const log = useRef<HTMLDivElement>(null);
	const bottom = useRef(true);
	const [scrolled, setScrolled] = useState(false);
	const [style, setStyle] = useState(0);
	const [importError, setImportError] = useState("");
	const file = useRef<HTMLInputElement>(null);
	const message = draft.trim() && (style === 0 ? draft.trim() : `${draft.trim()}\n\n${styles[style][1]}`);
	const tooLong = message.length > limit;

	useLayoutEffect(() => {
		const area = editor.current;
		if (area && visible) {
			area.style.height = "auto";
			area.style.height = `${area.scrollHeight}px`;
		}
	}, [draft, visible, editor, fresh]);

	useLayoutEffect(() => {
		const el = log.current;
		if (!el || !visible) return;
		if (busy || bottom.current) el.scrollTop = el.scrollHeight;
		const observer = new ResizeObserver(() => {
			if (bottom.current) el.scrollTop = el.scrollHeight;
		});
		observer.observe(el.firstElementChild!);
		return () => observer.disconnect();
	}, [messages, visible, busy]);
	useEffect(() => {
		bottom.current = true;
		setScrolled(false);
		setImportError("");
	}, [thread.id]);

	function submit() {
		if (!message || tooLong || state !== "ready") {
			editor.current?.focus();
			return;
		}
		if (unlock) return unlock();
		bottom.current = true;
		setDraft("");
		setImportError("");
		send(message);
	}

	async function insertFile(selected: File) {
		const area = editor.current;
		if (!area) return;
		setImportError("");
		try {
			if (selected.size > limit * 4) {
				setImportError("Файл слишком большой. Вставьте нужный фрагмент вручную.");
				return;
			}
			const text = new TextDecoder("utf-8", { fatal: true }).decode(await selected.arrayBuffer());
			if (area !== editor.current || !area.isConnected) return;
			if (!text.trim() || text.includes("\0")) throw new Error("Not a text file");
			const value = `${area.value}${area.value ? "\n\n" : ""}${selected.name}:\n${text}\n`;
			if (value.length > limit) {
				setImportError("Текст не помещается в сообщение. Лимит — 8 000 символов.");
				return;
			}
			setDraft(value);
			area.focus();
		} catch {
			setImportError("Выберите непустой текстовый файл в кодировке UTF-8.");
		}
	}

	return <div hidden={!visible} className={fresh ? "agent welcome" : "agent conversation"}>
		{fresh ? <>
			<Scene theme={theme} />
			<h1 className="headline">Чем займёмся?<span aria-hidden="true" /></h1>
		</> : <div className="thread-scroll" ref={log} onScroll={e => {
			const el = e.currentTarget;
			bottom.current = el.scrollHeight - el.scrollTop - el.clientHeight < 72;
			setScrolled(!bottom.current);
		}}>
			<div className="transcript" role="log" aria-label="Переписка">
				{state === "loading" && <p className="muted">Открываем чат…</p>}
				{messages.map((m, i) => m.role === "user" ? <div className="user-message" key={i}>{m.text}</div> : (
					<article className="bot-message" key={i}>
						<div className="byline"><Mascot size={30} />randamu</div>
						<Suspense fallback={<div className="plain">{m.text}</div>}>
							<Reply text={m.text} retry={i === messages.length - 1 && messages[i-1]?.role === "user" ? () => send(messages[i-1].text) : undefined} />
						</Suspense>
					</article>
				))}
				{busy && <div className="byline waiting" role="status"><Mascot size={36} mood="busy" />Думаю…</div>}
				{error && <div className="thread-error" role="alert"><Mascot size={32} mood="error" />{error}
					<button className="secondary" onClick={state === "failed" ? reload : () => send(messages[messages.length-1].text)}>Повторить</button>
				</div>}
				{!busy && files.length > 0 && <button className="file-link" onClick={openFiles}><Pixel name="folder" />Мои файлы ({files.length})</button>}
			</div>
		</div>}
		{(fresh || messages.length > 0) && <div className="composer-wrap">
			{!fresh && scrolled && <button className="jump icon-button" aria-label="К последнему ответу" onClick={() => { log.current!.scrollTop = log.current!.scrollHeight; }}><ArrowDown size={18}/></button>}
			{importError && <p role="alert" className="import-error">{importError}<button className="icon-button" aria-label="Закрыть ошибку" onClick={() => setImportError("")}><X size={15}/></button></p>}
			<form className="composer" onSubmit={event => { event.preventDefault(); submit(); }}>
				<textarea ref={editor} rows={1} value={draft} aria-label="Сообщение" aria-invalid={tooLong} placeholder="Спросите что-нибудь…" onChange={event => setDraft(event.target.value)} onKeyDown={event => {
					if (event.key === "Enter" && !event.nativeEvent.isComposing && !event.shiftKey && (enter || event.ctrlKey || event.metaKey)) {
						event.preventDefault();
						submit();
					}
				}} />
				<div className="toolbar">
					<input hidden ref={file} type="file" accept="text/*,.md,.csv,.ts,.json,.py,.js,.go,.yaml,.yml,.sql,.html,.xml" onChange={event => {
						const selected = event.target.files?.[0];
						if (selected) void insertFile(selected);
						event.target.value = "";
					}} />
					<button className="icon-button" type="button" title="Вставить текст из файла (UTF-8)" aria-label="Вставить текст из файла" onClick={() => file.current?.click()}><Paperclip size={19} /></button>
					<span className="tool-divider" />
					<Menu name="style" label="Стиль ответа" trigger={<><SlidersHorizontal size={16} /><span className="truncate">{styles[style][0]}</span></>}>
						{styles.map(([label], i) => <button key={i} type="button" className="item" aria-pressed={i === style} onClick={() => setStyle(i)}>{i ? label : "Автоматически"}{i === style && <Check size={16} className="check" />}</button>)}
					</Menu>
					{message.length > limit - 800 && <span className="limit" role={tooLong ? "alert" : undefined}>{message.length}/{limit}</span>}
					{busy ? <button className="send" key="stop" type="button" aria-label="Остановить" onClick={stop}><Square size={16} fill="currentColor" /></button> : (
						<button className="send" key="send" type="submit" disabled={tooLong} aria-label="Отправить"><ArrowUp size={23} /></button>
					)}
				</div>
			</form>
			{fresh && <div className="suggestions">
				{suggestions.map(([sprite, label, prompt]) => <button key={sprite} type="button" onClick={() => {
					setDraft(prompt + draft);
					editor.current?.focus();
				}}><Pixel name={sprite} size={19}/>{label}</button>)}
			</div>}
			{locked && <button className="unlock" onClick={unlock}>Чтобы начать диалог, добавьте ключ в пул →</button>}
		</div>}
		<footer className="agent-footer">
			{model && <span className="model"><Pixel name="star" size={13} />{model}</span>}
			<span><kbd>{enter ? "Enter" : "Ctrl + Enter"}</kbd> отправить</span>
			<span><kbd>Shift + Enter</kbd> новая строка</span>
		</footer>
	</div>;
}
