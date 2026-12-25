import { memo, useState, type ReactNode } from "react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import hljs from "highlight.js/lib/core";
import python from "highlight.js/lib/languages/python";
import javascript from "highlight.js/lib/languages/javascript";
import typescript from "highlight.js/lib/languages/typescript";
import bash from "highlight.js/lib/languages/bash";
import go from "highlight.js/lib/languages/go";
import json from "highlight.js/lib/languages/json";
import xml from "highlight.js/lib/languages/xml";
import css from "highlight.js/lib/languages/css";
import sql from "highlight.js/lib/languages/sql";
import { Check, Copy, RotateCw } from "lucide-react";

for (const [name, syntax] of Object.entries({ python, javascript, typescript, bash, go, json, xml, css, sql })) {
	hljs.registerLanguage(name, syntax);
}

function CopyText({ text }: { text: string }) {
	const [status, setStatus] = useState<"idle" | "ok" | "error">("idle");
	async function copy() {
		try {
			await navigator.clipboard.writeText(text);
			setStatus("ok");
		} catch {
			setStatus("error");
		}
	}
	return <button className="copy-text" onClick={copy} onBlur={() => setStatus("idle")} aria-live="polite">
		{status === "ok" ? <Check size={14}/> : <Copy size={14}/>}
		{status === "idle" ? "Копировать" : status === "ok" ? "Скопировано" : "Скопируйте вручную"}
	</button>;
}

function Code({ text, language }: { text: string; language: string }) {
	const highlighted = language && hljs.getLanguage(language) && hljs.highlight(text, { language }).value;
	return <div className="code-block">
		<div><span>{language || "text"}</span><CopyText text={text} /></div>
		<pre tabIndex={0}>{highlighted ? <code dangerouslySetInnerHTML={{ __html: highlighted }} /> : <code>{text}</code>}</pre>
	</div>;
}

function InlineLink({ href, children }: { href?: string; children?: ReactNode }) {
	if (!href || !/^https?:\/\//i.test(href)) return <>{children}</>;
	return <a href={href} target="_blank" rel="noreferrer">{children}</a>;
}

export default memo(function Reply({ text, retry }: { text: string; retry?: () => void }) {
	return <>
		<div className="markdown">
			<Markdown remarkPlugins={[remarkGfm]} skipHtml components={{
				a: InlineLink,
				img: ({ alt }) => <>{alt}</>,
				table: ({ children }) => <div className="table-wrap"><table>{children}</table></div>,
				pre: ({ node }) => {
					const code = node?.children[0];
					if (code?.type !== "element" || code.children[0]?.type !== "text") return null;
					const language = /language-([^ ,]+)/.exec(String(code.properties.className))?.[1] ?? "";
					return <Code text={code.children[0].value.replace(/\n$/, "")} language={language} />;
				},
			}}>{text}</Markdown>
		</div>
		<div className="reply-actions"><CopyText text={text} />
			{retry && <button className="copy-text" onClick={retry}><RotateCw size={14}/>Спросить ещё раз</button>}
		</div>
	</>;
});
