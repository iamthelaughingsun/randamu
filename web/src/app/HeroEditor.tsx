import { useState, type FormEvent } from "react";
import { Check, ChevronLeft, ChevronRight, Dices, LockKeyhole, Shield, Swords, Wind } from "lucide-react";
import {
	classes, coats, eyeColors, furColors, gearTier, markingColors, outfitColors, randomHero, type Hero,
} from "./hero";
import { useHero } from "./HeroState";
import HeroSprite from "./HeroSprite";
import Scene from "./Scene";
import Pixel from "./Pixel";
import type { Theme } from "./landscape";
import "./hero.css";

const palettes = [
	["Шерсть", "skin", furColors], ["Глаза", "eyes", eyeColors],
	["Узор", "hair_color", markingColors], ["Одежда", "outfit", outfitColors],
] as const;
const roles = Object.keys(classes) as Hero["class"][];

interface EditorProps {
	theme: Theme;
	guest: boolean;
	save: (hero: Hero) => Promise<void>;
	contribute: () => void;
	close: () => void;
}

export default function HeroEditor({ theme, guest, save, contribute, close }: EditorProps) {
	const { hero, level, created, gear: equipment } = useHero();
	const [draft, setDraft] = useState(hero);
	const [preview, setPreview] = useState<number | null>(null);
	const [busy, setBusy] = useState(false);
	const [error, setError] = useState("");
	const current = gearTier(level, equipment);
	const tier = preview ?? current;
	const gear = equipment[tier];
	const next = equipment[current + 1];
	const role = classes[draft.class];
	const power = Math.max(level, gear.level) - 1 + gear.bonus;
	const name = draft.name.trim();
	const valid = name.length > 0 && Array.from(name).length <= 24;

	async function submit(e: FormEvent) {
		e.preventDefault();
		if (busy || !valid) return;
		setBusy(true);
		setError("");
		try {
			await save({ ...draft, name });
			close();
		} catch {
			setBusy(false);
			setError("Не удалось сохранить героя. Ваши изменения остались в редакторе.");
		}
	}

	return <form className="character-editor" onSubmit={submit}>
		<div className="hero-sheet">
			<div className="hero-card">
				<Scene theme={theme}>
					<HeroSprite hero={draft} tier={tier} />
					<span className="hero-lvl">Ур. {level}</span>
					{tier !== current && <span className="hero-try">Примерка</span>}
				</Scene>
				<div className="hero-summary">
					<h2 className="truncate">{name || "Без имени"}</h2>
					<span>{role.title} · <b style={{color: gear.color}}>{gear.title}</b></span>
					<div className="hero-stats">
						<span><Swords size={16}/> <b>{role.attack + power * 2}</b> <small>Атака</small></span>
						<span><Shield size={16}/> <b>{role.defense + power}</b> <small>Защита</small></span>
						<span><Wind size={16}/> <b>{role.agility + Math.floor(power / 2)}</b> <small>Ловкость</small></span>
					</div>
				</div>
			</div>
			<button className="hero-progress" type="button" onClick={() => setPreview(current)}>
				<span><Pixel name="key" size={17} />Уникальных ключей: {level - 1}<ChevronRight size={16}/></span>
				{next ? <>
					<progress aria-label="Прогресс до нового комплекта" max={next.level - 1} value={level - 1}/>
					<small>До «{next.title}» осталось ключей: {next.level - level}</small>
				</> : <small>Открыты все комплекты</small>}
			</button>
		</div>
		<div className="hero-controls">
			<div className="hero-switch">
				<button type="button" aria-pressed={preview === null} onClick={() => setPreview(null)}>Персонаж</button>
				<button type="button" aria-pressed={preview !== null} onClick={() => setPreview(current)}>Экипировка</button>
			</div>
			{preview === null ? <fieldset disabled={busy} className="hero-form">
				<div className="hero-name">
					<label htmlFor="hero-name" className="caption">Имя героя</label>
					<input id="hero-name" className="input" value={draft.name} autoComplete="off" required placeholder="От 1 до 24 символов" aria-invalid={!valid} onChange={e => setDraft({ ...draft, name: e.target.value })} />
					<button className="secondary" type="button" aria-label="Случайный герой" title="Случайный герой" onClick={() => setDraft({...randomHero(), cosmetic: hero.cosmetic})}><Dices size={21}/></button>
					{!valid && <small role="alert">Введите имя от 1 до 24 символов.</small>}
				</div>
				<div className="hero-class" role="group" aria-label="Класс героя">
					<div className="caption">Класс</div>
					{roles.map(key => <button key={key} type="button" aria-pressed={key === draft.class} onClick={() => setDraft({ ...draft, class: key })}>
						<HeroSprite hero={{...draft, class: key}} tier={current} size={48} />
						<span>{classes[key].title}<small>{classes[key].weapon}</small></span>
					</button>)}
				</div>
				<div className="hero-options">
					<div className="caption">Внешность</div>
					<div className="hero-option">
						<span>Окрас</span>
						<div className="coat-picker">
							<button type="button" aria-label="Предыдущий окрас" onClick={() => setDraft({...draft, hair: (draft.hair + coats.length - 1) % coats.length})}><ChevronLeft size={17}/></button>
							<span aria-live="polite">{coats[draft.hair]}</span>
							<button type="button" aria-label="Следующий окрас" onClick={() => setDraft({...draft, hair: (draft.hair + 1) % coats.length})}><ChevronRight size={17}/></button>
						</div>
					</div>
					{palettes.map(([title, field, colors]) => <div key={field} className="hero-option" role="group" aria-label={title}>
						<span>{title}</span>
						<div className="hero-palette">{colors.map((color, i) => <button type="button" key={color} aria-label={`${title}: оттенок ${i + 1}`} aria-pressed={draft[field] === i} onClick={() => setDraft({...draft, [field]: i})}>
							<span style={{backgroundColor: color}}>{draft[field] === i && <Check size={14}/>}</span>
						</button>)}</div>
					</div>)}
				</div>
			</fieldset> : <div className="gear-list">
				<p>Новый уникальный ключ после проверки даёт один уровень. Лучший комплект надевается автоматически. Можно примерить любой.</p>
				{level > 1 && <p className="hero-achievement">Достижение: {level >= 11 ? "Хранитель пула" : level >= 4 ? "Верный союзник" : "Первый вклад"}</p>}
				{equipment.map((item, i) => <button key={item.title} type="button" aria-pressed={tier === i} onClick={() => setPreview(i)}>
					<HeroSprite hero={draft} tier={i} size={48}/>
					<span><b style={{color:item.color}}>{item.title}</b> · Ур. {item.level}<small>{i === current ? "Надето" : i < current ? "Открыто" : `Нужно ещё ключей: ${item.level - level}`}</small></span>
					{i > current ? <LockKeyhole size={16}/> : <Check size={17}/>}
				</button>)}
				<p>Удаление ключа не снижает уровень. Повторная сдача того же ключа не даёт опыта. Характеристики не влияют на лимиты ИИ.</p>
				<button type="button" className="secondary" onClick={contribute}><Pixel name="key"/>Перейти в пул ключей</button>
			</div>}
			{error && <p role="alert">{error}</p>}
			{preview === null && <div className="hero-actions">
				<small>{guest ? "Герой сохранится на этом устройстве. После входа его можно сохранить в профиле." : "Смена класса и внешности не сбросит уровень."}</small>
				<button className="secondary" type="button" onClick={close} disabled={busy}>Отмена</button>
				<button className="primary" disabled={!valid || busy} type="submit"><Check size={16}/>{busy ? "Сохранение…" : created ? "Сохранить" : "Создать героя"}</button>
			</div>}
		</div>
	</form>;
}
