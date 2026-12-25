import { useEffect, useRef, useState } from "react";
import { ArrowLeft, ArrowRight, ChevronRight, LogOut, Menu, PanelLeft, Plus, Settings2, Trash2, X } from "lucide-react";
import { Contribution, MyAPI } from "./AccountPanels";
import Agent from "./Agent";
import Files from "./Files";
import { themes, type Theme } from "./landscape";
import { starter } from "./hero";
import { Avatar, HeroContext } from "./HeroState";
import HeroEditor from "./HeroEditor";
import Pixel from "./Pixel";
import { Login, useSession } from "./Session";
import { useChats, type Conversation } from "./useChats";
import { Clock, Modal, ThemeMenu } from "./Windows";

const sections = {
	chat: { icon: "chat", title: "Новый чат" },
	files: { icon: "folder", title: "Мои файлы" },
	hero: { icon: "sword", title: "Персонаж" },
	pool: { icon: "key", title: "Пул ключей" },
	api: { icon: "terminal", title: "Мой API" },
} as const;
const pages = ["files", "hero", "pool", "api"] as const;
type Page = keyof typeof sections;
const compact = matchMedia("(max-width: 800px)");

export default function App() {
	const session = useSession();
	const { account, reload, showLogin, setShowLogin } = session;
	const ent = account?.entitlement;
	const allowed = !!ent && (ent.unlimited || ent.contributed_keys > 0);
	const chats = useChats(allowed ? account?.user.id : undefined, session.refreshQuota);
	const { thread, conversations } = chats;
	const sending = thread.state === "sending";
	const [page, setPage] = useState<Page>("chat");
	const [mobile, setMobile] = useState(compact.matches);
	const [drawer, setDrawer] = useState(false);
	const [collapsed, setCollapsed] = useState(false);
	const [modal, setModal] = useState<"settings" | "search" | "profile" | null>(null);
	const [deleting, setDeleting] = useState<Conversation | null>(null);
	const [deletion, setDeletion] = useState<"idle" | "pending" | "error">("idle");
	const [search, setSearch] = useState("");
	const [theme, setTheme] = useState<Theme>(() => {
		const saved = localStorage.getItem("randamu:world") as Theme;
		return Object.hasOwn(themes, saved) ? saved : "dusk";
	});
	const [still, setStill] = useState(() => localStorage.getItem("randamu:still") === "true");
	const [sendOnEnter, setSendOnEnter] = useState(() => localStorage.getItem("randamu:enter") !== "false");
	const [editorKey, setEditorKey] = useState(0);
	const editor = useRef<HTMLTextAreaElement>(null);
	const closeDrawer = useRef<HTMLButtonElement>(null);
	const sidebar = mobile ? drawer : !collapsed;
	const title = page === "chat" && thread.id
		? conversations.find(c => c.id === thread.id)?.title ?? thread.messages[0]?.text ?? "Диалог"
		: sections[page].title;

	useEffect(() => {
		function resize() {
			setMobile(compact.matches);
			setDrawer(false);
		}
		compact.addEventListener("change", resize);
		return () => compact.removeEventListener("change", resize);
	}, []);
	useEffect(() => {
		if (drawer) closeDrawer.current?.focus();
	}, [drawer]);
	useEffect(() => {
		localStorage.setItem("randamu:world", theme);
		localStorage.setItem("randamu:still", String(still));
		localStorage.setItem("randamu:enter", String(sendOnEnter));
	}, [theme, still, sendOnEnter]);

	function go(next: Page) {
		setPage(next);
		setDrawer(false);
		setModal(null);
	}

	function openThread(id: string) {
		if (sending) return;
		go("chat");
		if (id !== thread.id || !id) {
			setEditorKey(key => key + 1);
			void chats.open(id);
		}
		if (!id) requestAnimationFrame(() => editor.current?.focus());
	}

	function openSearch() {
		setDrawer(false);
		setSearch("");
		setModal("search");
	}

	useEffect(() => {
		function shortcut(e: KeyboardEvent) {
			if (showLogin || deleting || modal) return;
			if ((e.metaKey || e.ctrlKey) && e.code === "KeyK") {
				e.preventDefault();
				openSearch();
			} else if (e.altKey && e.code === "KeyN") {
				e.preventDefault();
				openThread("");
			} else if (e.key === "Escape" && drawer) {
				setDrawer(false);
			} else if (e.code === "Slash" && !e.shiftKey && !(e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement)) {
				e.preventDefault();
				go("chat");
				requestAnimationFrame(() => editor.current?.focus());
			}
		}
		window.addEventListener("keydown", shortcut);
		return () => window.removeEventListener("keydown", shortcut);
	});

	function requireAccess() {
		if (!account) setShowLogin(true);
		else go("pool");
	}

	async function remove() {
		if (!deleting) return;
		setDeletion("pending");
		try {
			await chats.remove(deleting.id);
			if (thread.id === deleting.id) setEditorKey(key => key + 1);
			setDeleting(null);
			setDeletion("idle");
		} catch {
			setDeletion("error");
		}
	}

	const matches = modal === "search" ? conversations.filter(c => c.title.toLowerCase().includes(search.trim().toLowerCase())) : [];
	const accountProps = account && { ...account, reload, openChat: () => go("chat") };
	const rank = ent?.rank === "user" ? "Участник" : ent?.rank;
	const name = account?.user.name || "Аккаунт";

	const level = account?.user.hero_level ?? 1;
	const saved = account ? account.user.character : session.guestHero;
	return <HeroContext.Provider value={{
		hero: saved ?? session.guestHero ?? starter, level, created: !!saved, open: () => go("hero"),
	}}>
	<div className={`desktop${still ? " still" : ""}`} data-world={theme}>
		{drawer && <button className="shade" aria-label="Закрыть меню" tabIndex={-1} onClick={() => setDrawer(false)} />}
		{sidebar && <aside className="sidebar" aria-label="Боковое меню">
			<div className="brand-row">
				<button className="brand" onClick={() => go("chat")}><Pixel name="sword" size={31} />randamu</button>
				{mobile && <button ref={closeDrawer} className="icon-button" aria-label="Свернуть меню" onClick={() => setDrawer(false)}><X size={20} /></button>}
			</div>
			<button className="new-chat primary" disabled={sending} onClick={() => openThread("")}><Plus size={19} />Новый чат<kbd className="desktop-only">Alt N</kbd></button>
			<nav className="side-links" aria-label="Разделы">
				<button className="item" onClick={openSearch}><Pixel name="search" />Поиск чатов<kbd className="desktop-only">Ctrl K</kbd></button>
				{pages.map(key => <button key={key} className={`item${key === page ? " current" : ""}`} aria-current={page === key ? "page" : undefined} onClick={() => go(key)}>
					<Pixel name={sections[key].icon} />{sections[key].title}
					{key === "hero" && <span className="count">Ур. {level}</span>}
					{key === "files" && chats.files.length > 0 && <span className="count">{chats.files.length}</span>}
				</button>)}
			</nav>
			<section className="history">
				<h2 className="caption">История чатов</h2>
				<div className="history-content">
					{chats.historyError && <button className="item" onClick={chats.list}>Загрузить историю заново</button>}
					{!chats.historyError && !conversations.length && <div className="no-history">
						<svg aria-hidden="true" width="48" height="38" viewBox="0 0 24 19" fill="currentColor" shapeRendering="crispEdges">
							<path fillRule="evenodd" d="M2 1h16v1h1v1h1v9h-1v1h-1v1h-7v1H9v1H7v1H5v-3H2v-1H1v-1H0V3h1V2h1zM2 3v9h5v2h1v-1h2v-1h8V3z"/>
							<path d="M5 7h2v2H5zM9 7h2v2H9zM13 7h2v2h-2zM21 5h1v1h1v9h-1v1h-2v3h-2v-1h-2v-1h-2v-1h-3v-1h5v1h2v1h1v-2h2z"/>
						</svg>Здесь появятся<br />ваши диалоги
					</div>}
					{conversations.map(c => <div key={c.id} className={`thread${thread.id === c.id && page === "chat" ? " active" : ""}`}>
						<button className="item" disabled={sending} title={c.title} onClick={() => openThread(c.id)}><Pixel name="chat" size={15} /><span className="truncate">{c.title}</span></button>
						<button className="icon-button" disabled={sending} aria-label={`Удалить чат: ${c.title}`} onClick={() => { setDeletion("idle"); setDeleting(c); }}><Trash2 size={15} /></button>
					</div>)}
				</div>
			</section>
			<div className="bottom-links">
				{ent && <button className="quota" onClick={() => go("pool")}>
					<span><Pixel name="bolt" size={16} />{chats.quotaError ? "Обновите лимит" : ent.unlimited ? "Безлимит" : ent.entitlement_today ? `${ent.remaining_today.toLocaleString("ru-RU")} токенов` : ent.contributed_keys ? "Лимит не задан" : "Добавить ключ"}</span>
					{!ent.unlimited && ent.entitlement_today > 0 && <meter aria-label="Остаток токенов" max={ent.entitlement_today} value={ent.remaining_today} />}
				</button>}
				<button className="item" onClick={() => setModal("settings")}><Settings2 size={19} />Настройки</button>
				<button className="profile" onClick={() => account ? setModal("profile") : setShowLogin(true)}>
					<span className="portrait"><Avatar size={36} /></span>
					<div><strong className="truncate">{account ? name : session.busy ? "Входим…" : "Гость"}</strong><small>{account ? rank : "Войти через Telegram"}</small></div>
					<ChevronRight size={17} className="muted" />
				</button>
			</div>
		</aside>}
		<main className="workspace" inert={drawer}>
			<header className="topbar">
				<button className="icon-button" aria-label={sidebar ? "Скрыть меню" : "Показать меню"} aria-expanded={sidebar} onClick={() => mobile ? setDrawer(true) : setCollapsed(!collapsed)}>
					{mobile ? <Menu size={21} /> : <PanelLeft size={19} />}
				</button>
				<span className="bar-line" />
				{page !== "chat" && <button className="icon-button" aria-label="К диалогу" onClick={() => go("chat")}><ArrowLeft size={18} /></button>}
				{mobile && page === "chat" && !thread.id
					? <span className="topbar-title mobile-brand">randamu</span>
					: <span className="topbar-title truncate" title={title}>{title}</span>}
				{page === "chat" && thread.id && <button className="icon-button" aria-label="Начать новый диалог" disabled={sending} onClick={() => openThread("")}><Plus size={19} /></button>}
				<ThemeMenu theme={theme} choose={setTheme} />
				{mobile && page === "chat" && !thread.id && <button className="portrait mobile-account" aria-label={account ? "Профиль" : "Войти через Telegram"} onClick={() => account ? setModal("profile") : setShowLogin(true)}>
					<Avatar size={28} />
				</button>}
				<span className="bar-line" /><Clock />
			</header>
			<Agent key={editorKey} visible={page === "chat"} theme={theme} editor={editor} thread={thread} model={chats.model}
				files={chats.files} openFiles={() => go("files")} enter={sendOnEnter} locked={!!account && !allowed}
				unlock={allowed ? undefined : requireAccess} reload={() => void chats.open(thread.id)} send={chats.send} stop={chats.stop} />
			{page === "hero" && <div className="panel-scroll character-page">
				<HeroEditor key={account?.user.id ?? "guest"} theme={theme} guest={!account}
					save={session.saveHero} contribute={requireAccess} close={() => go("chat")} />
			</div>}
			{(page === "files" && !allowed || page !== "chat" && page !== "hero" && !account) && <div className="panel-scroll">
				<Access page={page} authenticated={!!account} proceed={requireAccess} />
			</div>}
			{accountProps && <>
				{allowed && page === "files" && <div className="panel-scroll"><Files files={chats.files} state={chats.fileStatus} reload={chats.loadFiles} openChat={accountProps.openChat} /></div>}
				<div className="panel-scroll" hidden={page !== "pool"}><Contribution {...accountProps} /></div>
				<div className="panel-scroll" hidden={page !== "api"}><MyAPI {...accountProps} /></div>
			</>}
		</main>

		{showLogin ? <Modal title="Вход" close={() => setShowLogin(false)}><Login {...session} /></Modal> : deleting ? (
			<Modal title="Удалить чат" close={() => { if (deletion !== "pending") setDeleting(null); }}>
				<div className="dialog-body">
					<h2>Удалить чат?</h2><p>История «{deleting.title}» будет удалена. Файлы останутся в рабочей папке.</p>
					{deletion === "error" && <p role="alert">Не удалось удалить чат.</p>}
					<div className="dialog-actions">
						<button className="secondary" disabled={deletion === "pending"} onClick={() => setDeleting(null)}>Отмена</button>
						<button className="danger" disabled={deletion === "pending"} onClick={remove}>Удалить</button>
					</div>
				</div>
			</Modal>
		) : modal && <Modal title={{ search: "Поиск чатов", profile: "Профиль", settings: "Настройки" }[modal]} close={() => setModal(null)}>
			<div className="dialog-body">
				{modal === "settings" && <>
					<h2>Настройки</h2>
					<label className="preference"><input type="checkbox" checked={!still} onChange={() => setStill(!still)} />Анимация сцены и маскота</label>
					<label className="preference"><input type="checkbox" checked={sendOnEnter} onChange={() => setSendOnEnter(!sendOnEnter)} />Отправлять по Enter</label>
					<div className="shortcuts">
						<span>Новый чат <kbd>Alt + N</kbd></span><span>Поиск чатов <kbd>Ctrl + K</kbd></span><span>Перейти к вводу <kbd>/</kbd></span>
						<span>Отправить <kbd>{sendOnEnter ? "Enter" : "Ctrl + Enter"}</kbd></span>
					</div>
					{chats.model && <p>Модель агента: <code>{chats.model}</code></p>}
				</>}
				{modal === "profile" && <>
					<h2>Профиль</h2>
					<div className="account-info"><Avatar size={48} /><div className="truncate">{name}<small>{rank}</small></div></div>
					<button className="item" onClick={() => go("hero")}><Pixel name="sword" />Изменить героя</button>
					<button className="secondary" onClick={() => { setModal(null); void session.login(); }}>Обновить вход</button>
					<button className="item" onClick={() => { session.logout(); setEditorKey(key => key + 1); go("chat"); }}><LogOut size={18} />Выйти из аккаунта</button>
				</>}
				{modal === "search" && <>
					<h2>Поиск чатов</h2>
					<input className="input" type="search" placeholder="Название диалога" aria-label="Название диалога" value={search} onChange={e => setSearch(e.target.value)} onKeyDown={e => {
						if (e.key === "Enter" && matches.length) openThread(matches[0].id);
					}} />
					<div className="results">
						{!matches.length && <p>{!account ? "Войдите, чтобы искать по истории чатов." : conversations.length ? "Совпадений нет" : "В истории пока нет чатов."}</p>}
						{matches.map(c => <button key={c.id} disabled={sending} className="item" onClick={() => openThread(c.id)}><Pixel name="chat" size={16} /><span className="truncate">{c.title}</span></button>)}
					</div>
					{!account && <button className="primary" onClick={() => { setModal(null); setShowLogin(true); }}>Войти через Telegram</button>}
				</>}
			</div>
		</Modal>}
	</div>
	</HeroContext.Provider>;
}

function Access({ page, authenticated, proceed }: { page: Page; authenticated: boolean; proceed: () => void }) {
	return <div className={`info-box dialog-body${page === "api" ? " wide" : ""}`}>
		{page === "files" ? <Avatar size={58} /> : <Pixel name={sections[page].icon} size={44} />}
		<h2>{sections[page].title}</h2>
		{page === "files" && <p>Здесь можно скачать документы, таблицы и архивы, которые создаёт агент. Файлы доступны во всех ваших чатах.</p>}
		{page === "pool" && <p>Добавьте API-ключ провайдера и получите доступ к чату и API. Вам остаётся 70% суточного лимита, а 30% получает сообщество. Участники с рангом premium и администраторы пользуются агентом без ключа.</p>}
		{page === "api" && <>
			<p>Один ключ <code>rnd_…</code> для Gemini и OpenAI-совместимых сервисов. Randamu распределяет запросы между ключами провайдера и следит за лимитами.</p>
			<a href="https://api.randamu.crssr.ru">api.randamu.crssr.ru</a>
			<pre>{`curl "https://api.randamu.crssr.ru/v1beta/models/$MODEL:generateContent" \\\n  -H "x-goog-api-key: $RANDAMU_API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{"contents":[{"parts":[{"text":"Привет"}]}]}'`}</pre>
			<p>Для OpenAI SDK добавьте к базовому URL <code>/openai/&lt;provider&gt;</code> и передайте ключ в <code>Authorization: Bearer</code>.</p>
		</>}
		<button className="primary" onClick={proceed}>{authenticated ? "Добавить ключ" : "Войти через Telegram"}<ArrowRight size={17} /></button>
	</div>;
}
