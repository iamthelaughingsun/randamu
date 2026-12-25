import { createContext, useContext } from "react";
import { classes, equipment, gearTier, type Hero } from "./hero";
import HeroSprite from "./HeroSprite";

interface HeroState {
	hero: Hero;
	level: number;
	created: boolean;
	open: () => void;
}

export const HeroContext = createContext<HeroState | null>(null);

export function useHero() {
	return useContext(HeroContext)!;
}

export function Avatar({ size, portrait = true }: { size: number; portrait?: boolean }) {
	const { hero, level } = useHero();
	return <HeroSprite hero={hero} tier={gearTier(level)} size={size} portrait={portrait} />;
}

export function Reward({ previous }: { previous: number }) {
	const { hero, level, open } = useHero();
	const tier = gearTier(level);
	const improved = tier > gearTier(previous);
	return <button className="reward" type="button" onClick={open}>
		<HeroSprite hero={hero} tier={tier} size={100} />
		<strong>{level > previous ? `Новый уровень: ${level}!` : `${hero.name} · Ур. ${level}`}</strong>
		<span>{improved ? `Новая экипировка: ${equipment[tier].title}` : `${classes[hero.class].title} · ${equipment[tier].title}`}</span>
	</button>;
}
