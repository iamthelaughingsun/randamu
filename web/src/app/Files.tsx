import { useState } from "react";
import { Download, RefreshCw } from "lucide-react";
import { downloadAgentFile } from "./api";
import Pixel from "./Pixel";
import type { AgentFile } from "./useChats";

interface FilesProps {
	files: AgentFile[];
	state: "loading" | "ready" | "error";
	reload: () => void;
	openChat: () => void;
}

const date = new Intl.DateTimeFormat("ru-RU", { dateStyle: "short", timeStyle: "short" });

export default function Files({ files, state, reload, openChat }: FilesProps) {
	const [query, setQuery] = useState("");
	const [downloading, setDownloading] = useState("");
	const [error, setError] = useState("");
	const shown = files.filter(f => f.path.toLowerCase().includes(query.trim().toLowerCase()));

	async function download(path: string) {
		setError("");
		setDownloading(path);
		try {
			await downloadAgentFile(path);
		} catch {
			setError(`Не удалось скачать ${path}. Обновите список файлов.`);
		} finally {
			setDownloading("");
		}
	}

	return <section className="file-view">
		<header>
			<h1 className="panel-title">Мои файлы</h1>
			<button className="secondary" disabled={state === "loading"} onClick={reload}><RefreshCw size={16}/>Обновить</button>
		</header>
		{error && <p role="alert">{error}</p>}
		{state === "error" && <p role="alert">Не удалось загрузить список файлов.</p>}
		{state === "loading" && !files.length && <p role="status">Загрузка…</p>}
		{state === "ready" && !files.length && <div className="info-box dialog-body login">
			<Pixel name="folder" size={48} /><h2>Папка пуста</h2>
			<p>Попросите агента собрать презентацию, документ или архив с кодом. Готовые файлы появятся здесь.</p>
			<button className="primary" onClick={openChat}>Перейти в чат</button>
		</div>}
		{files.length > 0 && <>
			<input className="input" type="search" value={query} onChange={event => setQuery(event.target.value)} aria-label="Поиск по файлам" placeholder="Поиск по файлам…" />
			{shown.length === 0 && <p className="muted">Файлов с таким названием нет.</p>}
			<div>{shown.map(({ path, size, mtime }) => {
				const icon = /\.pptx?$/i.test(path) ? "slides" : /\.(xlsx?|csv)$/i.test(path) ? "sheet" : /\.(zip|py|js|ts|go)$/i.test(path) ? "code" : "report";
				return <button key={path} className="file-entry item" onClick={() => void download(path)} disabled={!!downloading} aria-label={`Скачать ${path}`}>
					<Pixel name={icon} size={26} />
					<span>{path}<small>{date.format(mtime * 1000)} · {size < 1024 ? `${size} Б` : size < 1048576 ? `${(size / 1024).toFixed(1)} КБ` : `${(size / 1048576).toFixed(1)} МБ`}</small></span>
					{downloading === path ? "…" : <Download size={18} />}
				</button>;
			})}</div>
		</>}
	</section>;
}
