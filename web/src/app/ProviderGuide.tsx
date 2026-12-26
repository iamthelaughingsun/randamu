import { useEffect, useState } from "react";
import { ArrowLeft, ArrowRight, BookOpen, Check, ExternalLink } from "lucide-react";
import { api } from "./api";
import gemini from "./gemini-login.png";
import groq from "./groq-login.png";

// Keep credential destinations independent of editable copy.
const issuers = {
	gemini: {
		console: "https://aistudio.google.com/apikey",
		pricing: "https://ai.google.dev/gemini-api/docs/pricing",
		docs: "https://ai.google.dev/gemini-api/docs/api-key",
		image: gemini,
	},
	groq: {
		console: "https://console.groq.com/keys",
		pricing: "https://groq.com/pricing",
		docs: "https://console.groq.com/docs/quickstart",
		image: groq,
	},
};

type Guide = {
	id: keyof typeof issuers;
	title: string;
	steps: { text: string; image?: string }[];
	cost: string;
	troubleshooting: string;
};

export function ProviderGuide({ providerId, onFinish }: { providerId: string; onFinish: () => void }) {
	const [guide, setGuide] = useState<Guide>();
	const [status, setStatus] = useState<"loading" | "ready" | "failed">("loading");
	const [index, setIndex] = useState(0);
	const [open, setOpen] = useState(true);
	useEffect(() => {
		if (status !== "loading") return;
		const request = new AbortController();
		api<Guide | undefined>(`/content/guides/${providerId}`, { signal: request.signal }).then(data => {
			if (request.signal.aborted) return;
			setGuide(data);
			setStatus("ready");
		}).catch(() => {
			if (!request.signal.aborted) setStatus("failed");
		});
		return () => request.abort();
	}, [providerId, status]);

	if (status === "loading") return <p>Загружаем инструкцию…</p>;
	if (status === "failed") return (
		<div className="ac-row ac-error">Не удалось загрузить инструкцию.
			<button className="ac-btn" type="button" onClick={() => setStatus("loading")}>Повторить</button>
		</div>
	);
	if (!guide) return <p>Создайте отдельный API-ключ в личном кабинете выбранного провайдера.</p>;
	const issuer = issuers[guide.id];
	const step = guide.steps[index];
	const last = index === guide.steps.length - 1;
	function finish() {
		setOpen(false);
		onFinish();
	}
	return (
		<section className="ac-guide ac-stack">
			<div className="ac-row ac-between">
				<button className="ac-quiet" type="button" onClick={() => setOpen(!open)} aria-expanded={open}>
					<BookOpen size={16} />{open ? guide.title : "Как получить ключ?"}
				</button>
				{open && <button className="ac-quiet" type="button" onClick={finish}>У меня есть ключ</button>}
			</div>
			{open && <>
				<div className="ac-row"><span className="ac-mono">Шаг {index + 1} из {guide.steps.length}</span>
					<progress value={index + 1} max={guide.steps.length} aria-label="Получение ключа" />
				</div>
				<div className="ac-guide-step">
					<div className="ac-stack">
						<strong>{step.text}</strong>
						<a className="ac-btn" href={issuer.console} target="_blank" rel="noreferrer">{guide.title} <ExternalLink size={14} /></a>
					</div>
					{step.image && <details className="ac-shot">
						<summary>Снимок экрана · шаг {index + 1}</summary>
						<img src={step.image === guide.id ? issuer.image : step.image} alt={`Шаг ${index + 1} в ${guide.title}`} />
					</details>}
				</div>
				<div className="ac-row ac-between">
					<button className="ac-btn" type="button" disabled={!index} onClick={() => setIndex(index - 1)}><ArrowLeft size={14} />Назад</button>
					<button className="ac-btn" type="button" onClick={last ? finish : () => setIndex(index + 1)}>
						{last ? <>Ввести ключ <Check size={14} /></> : <>Далее <ArrowRight size={14} /></>}
					</button>
				</div>
			</>}
			<p>{guide.cost} <a href={issuer.pricing} target="_blank" rel="noreferrer">Тарифы</a></p>
			<details><summary>Не получается создать или добавить ключ?</summary>
				<p>{guide.troubleshooting} <a href={issuer.docs} target="_blank" rel="noreferrer">Документация</a></p>
			</details>
		</section>
	);
}
