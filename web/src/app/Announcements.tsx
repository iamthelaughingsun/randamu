import { useEffect, useState } from "react";
import { ChevronRight, Megaphone, X } from "lucide-react";
import { api } from "./api";
import "./account.css";

type Notice = { id: string; updated_at: string; title: string; body: string };
const revision = (notice: Notice) => `${notice.id}:${notice.updated_at}`;

export function Announcements() {
	const [items, setItems] = useState<Notice[]>([]);
	const [hidden, setHidden] = useState<string[]>([]);
	const [index, setIndex] = useState(0);
	useEffect(() => {
		let active: AbortController | undefined;
		async function refresh() {
			if (document.hidden || active) return;
			active = new AbortController();
			try {
				const data = await api<Notice[]>("/content", { signal: active.signal });
				if (!active.signal.aborted) setItems(data);
			} catch {
				// An interrupted refresh should not hide the last published notice.
			} finally {
				active = undefined;
			}
		}
		void refresh();
		const timer = window.setInterval(refresh, 120000);
		document.addEventListener("visibilitychange", refresh);
		return () => {
			active?.abort();
			window.clearInterval(timer);
			document.removeEventListener("visibilitychange", refresh);
		};
	}, []);
	const visible = items.filter(item => !hidden.includes(revision(item)));
	if (!visible.length) return null;
	const current = index % visible.length;
	const item = visible[current];
	return (
		<aside className="ac-announcement" aria-label="Объявления" key={revision(item)}>
			<Megaphone size={18} />
			<details>
				<summary>{item.title}</summary>
				<p>{item.body}</p>
			</details>
			{visible.length > 1 && <button type="button" className="ac-quiet" aria-label="Следующее объявление" onClick={() => setIndex(current + 1)}>
				{current + 1}/{visible.length}<ChevronRight size={15} />
			</button>}
			<button type="button" className="ac-quiet" aria-label="Скрыть объявление" onClick={() => setHidden([...hidden, revision(item)])}><X size={17} /></button>
		</aside>
	);
}
