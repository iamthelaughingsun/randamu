import { AppBar } from "@skeletonlabs/skeleton-react";

const API_BASE = "https://api.randamu.crssr.ru";
const APP_URL = "https://app.randamu.crssr.ru";
const EXAMPLE = `curl ${API_BASE}/v1beta/models/gemini-2.5-flash:generateContent \
  -H "x-goog-api-key: rnd_ВАШ_КЛЮЧ" \
  -H "Content-Type: application/json" \
  -d '{"contents":[{"parts":[{"text":"Привет"}]}]}'`;

const features: [string, string][] = [
	["Один ключ", "Получаете ключ rnd_… в Telegram-приложении и работаете только с ним."],
	["Gemini и OpenAI API", "Нативный протокол Gemini и любой OpenAI-совместимый провайдер через /openai/<provider>/v1/…"],
	["Пул и лимиты", "Запросы распределяются по пулу ключей провайдера, ошибки и квоты видны в панели."],
];

export default function App() {
	return (
		<div className="min-h-screen">
			<AppBar>
				<AppBar.Toolbar className="grid-cols-[auto_1fr_auto]">
					<AppBar.Lead>
						<span className="text-xl font-bold">randamu</span>
					</AppBar.Lead>
					<AppBar.Headline />
					<AppBar.Trail>
						<a className="btn btn-sm preset-filled" href={APP_URL}>
							Открыть приложение
						</a>
					</AppBar.Trail>
				</AppBar.Toolbar>
			</AppBar>

			<main className="mx-auto w-full max-w-4xl space-y-8 p-4 py-10">
				<section className="space-y-4">
					<h1 className="h1">Прокси для LLM API с пулом ключей</h1>
					<p className="max-w-2xl text-lg opacity-70">
						randamu выдаёт пользователям ключи вида <code className="code">rnd_…</code> и проксирует
						запросы к Gemini и OpenAI-совместимым провайдерам, следя за здоровьем пула ключей и лимитами.
					</p>
					<div className="flex flex-wrap gap-2">
						<a className="btn preset-filled" href={APP_URL}>
							Получить ключ в Telegram
						</a>
						<a className="btn preset-tonal" href={API_BASE}>
							{API_BASE.replace("https://", "")}
						</a>
					</div>
				</section>

				<section className="grid gap-4 md:grid-cols-3">
					{features.map(([title, text]) => (
						<div key={title} className="card preset-filled-surface-100-900 space-y-2 p-4">
							<h2 className="h5">{title}</h2>
							<p className="text-sm opacity-70">{text}</p>
						</div>
					))}
				</section>

				<section className="card preset-filled-surface-100-900 space-y-3 p-4">
					<h2 className="h4">Пример запроса</h2>
					<pre className="code block overflow-x-auto p-3 text-xs select-all">{EXAMPLE}</pre>
					<p className="text-sm opacity-70">
						OpenAI-совместимые провайдеры: <code className="code">{API_BASE}/openai/&lt;provider&gt;/v1/chat/completions</code>{" "}
						с заголовком <code className="code">Authorization: Bearer rnd_…</code>.
					</p>
				</section>
			</main>
		</div>
	);
}
