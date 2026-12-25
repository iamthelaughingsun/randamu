import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { Check, ChevronDown, Clock3, X } from "lucide-react";
import { themes, type Theme } from "./landscape";
import Pixel from "./Pixel";

export function Modal({ title, children, close }: { title: string; children: ReactNode; close: () => void }) {
	const dialog = useRef<HTMLDialogElement>(null);
	useLayoutEffect(() => {
		const el = dialog.current!;
		el.showModal();
		el.querySelector("input[type=search]")?.scrollIntoView({ block: "nearest" });
		el.querySelector<HTMLInputElement>("input[type=search]")?.focus();
		return () => el.close();
	}, []);
	return <dialog ref={dialog} aria-label={title} onCancel={close} onClick={event => {
		if (event.target === dialog.current) close();
	}}>
		<button className="icon-button close-dialog" onClick={close} aria-label="Закрыть"><X size={19} /></button>
		{children}
	</dialog>;
}

interface MenuProps {
	name: string;
	label: string;
	trigger: ReactNode;
	children: ReactNode;
}

export function Menu({ name, label, trigger, children }: MenuProps) {
	const [open, setOpen] = useState(false);
	const anchor = useRef<HTMLDivElement>(null);
	const button = useRef<HTMLButtonElement>(null);
	useEffect(() => {
		if (!open) return;
		function outside(event: Event) {
			if (!anchor.current?.contains(event.target as Node)) setOpen(false);
		}
		function escape(event: KeyboardEvent) {
			if (event.key === "Escape") {
				setOpen(false);
				button.current?.focus();
			}
		}
		document.addEventListener("pointerdown", outside);
		document.addEventListener("focusin", outside);
		document.addEventListener("keydown", escape);
		return () => {
			document.removeEventListener("pointerdown", outside);
			document.removeEventListener("focusin", outside);
			document.removeEventListener("keydown", escape);
		};
	}, [open]);
	return <div ref={anchor} className="pop-anchor">
		<button ref={button} className={`${name}-button`} type="button" aria-label={label} aria-expanded={open} onClick={() => setOpen(!open)}>
			{trigger}<ChevronDown size={14} />
		</button>
		{open && <div className={`popover ${name}-list`} role="group" aria-label={label} onClick={() => { setOpen(false); button.current?.focus(); }}>{children}</div>}
	</div>;
}

export function ThemeMenu({ theme, choose }: { theme: Theme; choose: (theme: Theme) => void }) {
	return <Menu name="theme" label="Сменить тему" trigger={<><Pixel name="palette" size={18} />{themes[theme]}</>}>
		{(Object.keys(themes) as Theme[]).map(id => <button key={id} type="button" className="item" onClick={() => choose(id)} aria-pressed={id === theme}>
			<span className="swatches" data-world={id}><i/><i/><i/></span>{themes[id]}
			{id === theme && <Check size={16} className="check" />}
		</button>)}
	</Menu>;
}

const timeFormat = new Intl.DateTimeFormat("ru-RU", { hour: "2-digit", minute: "2-digit" });
export function Clock() {
	const [time, setTime] = useState(() => new Date());
	useEffect(() => {
		const timer = window.setTimeout(() => setTime(new Date()), 60000 - Date.now() % 60000);
		return () => clearTimeout(timer);
	}, [time]);
	return <time className="clock" dateTime={time.toISOString()}><Clock3 size={15} />{timeFormat.format(time)}</time>;
}
