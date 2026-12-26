import { memo } from "react";
import type { Hero } from "./hero";

interface SpriteProps {
	hero: Hero;
	tier: number;
	size?: number;
	portrait?: boolean;
	fireside?: boolean;
}

const classColumn = { knight: 0, mage: 1, ranger: 2, rogue: 3 };

// Sheets use the saved palette indices. Percentage offsets keep each cell
// aligned with the viewport even in portraits smaller than the source grid.
function layer(name: string, columns = 1, rows = 1, column = 0, row = 0, className?: string) {
	return <span className={className} style={{
		backgroundImage: `url(/assets/pixel/${name}.png)`,
		backgroundSize: `${columns * 100}% ${rows * 100}%`,
		backgroundPosition: `${column * 100 / Math.max(1, columns - 1)}% ${row * 100 / Math.max(1, rows - 1)}%`,
	}} />;
}

export default memo(function HeroSprite({ hero, tier, size = 40, portrait = false, fireside = false }: SpriteProps) {
	const { outfit, skin, hair, hair_color, eyes } = hero;
	const job = classColumn[hero.class];
	const light = Number(fireside);
	const palette = skin * 8 + hair_color;
	const head = <span className="cat-head">
		{layer("face", 48, 12, palette, hair + light * 6)}
		{fireside && layer("rim", 1, 1, 0, 0, "fire-rim")}
		{layer("eyes", 6, 2, eyes, light, "hero-eye")}
		{layer("hat", 8, 20, outfit, tier * 4 + job)}
	</span>;

	return <span aria-hidden="true" className={`hero-sprite${portrait ? " bust" : fireside ? " fireside" : ""}`}
		style={{ width: `var(--hero-size, ${size}px)`, height: `var(--hero-size, ${size}px)` }}>
		{portrait ? layer("portrait", 8, 5, outfit, tier) : <>
			{layer("shadow", 1, 2, 0, light, "cat-shadow")}
			{tier === 4 && layer("aura", 1, 1, 0, 0, "aura")}
			{layer("weapon", 4, 5, job, tier)}
			{layer("back", 8, 30, outfit, tier * 6 + skin)}
			{layer("paws", 8, 12, hair_color, skin + light * 6)}
			{layer("armor", 8, 10, outfit, tier + (hero.class === "knight" ? 5 : 0))}
			{layer(`tail-${hair}`, 12, 48, 0, palette, "cat-tail")}
		</>}
		{hero.cosmetic && layer(`scarf-${hero.cosmetic}${portrait ? "-portrait" : ""}`)}
		{head}
	</span>;
});
