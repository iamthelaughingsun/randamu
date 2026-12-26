import { memo, useLayoutEffect, useRef, type ReactNode } from "react";
import { Pencil } from "lucide-react";
import { classes, gearTier } from "./hero";
import { useHero } from "./HeroState";
import HeroSprite from "./HeroSprite";
import { placeLandscape, type Theme } from "./landscape";

function Campfire() {
	return <div className="fire" aria-hidden="true">
		<span className="flame-frame" />
		{[6, 9, 12, 15, 17, 20, 23].map((x, i) => <i key={x} style={{ left: `calc(${x} * var(--px))`, animationDelay: `${-i * .43}s` }} />)}
	</div>;
}

function Camp() {
	const { hero, level, gear, created, open } = useHero();
	return <button className="camp" type="button" aria-label={created ? `Изменить персонажа: ${hero.name}` : "Создать персонажа"} onClick={open}>
		<HeroSprite hero={hero} tier={gearTier(level, gear)} fireside />
		<Campfire />
		<span className="camp-label">{created ? <><b className="truncate">{hero.name}</b> · {classes[hero.class].title} · Ур. {level}</> : "Создать героя"}<Pencil size={12}/></span>
	</button>;
}

export default memo(function Scene({ theme, children }: { theme: Theme; children?: ReactNode }) {
	const scene = useRef<HTMLDivElement>(null);
	const closeup = !!children;
	useLayoutEffect(() => {
		const el = scene.current!;
		const observer = new ResizeObserver(([{ contentRect: { width, height } }]) => {
			if (height && width) placeLandscape(el, theme, width, height, closeup);
		});
		observer.observe(el);
		return () => observer.disconnect();
	}, [theme, closeup]);

	return <div ref={scene} className="scene">
		{children ?? <Camp />}
	</div>;
});
