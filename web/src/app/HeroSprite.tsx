import { memo } from "react";
import { equipment, eyeColors, furColors, markingColors, outfitColors, type Hero } from "./hero";

const ink = "#20172e";
const markings = [
	"M14 8H16V11H14ZM18 7H21V10H20V12H19V10H18ZM23 8H25V11H23ZM9 14H12V15H9ZM9 16H13V17H9ZM27 14H30V15H27ZM26 16H30V17H26Z",
	"M10 9H13V8H16V10H18V15H17V17H12V16H10ZM22 8H25V10H22ZM27 16H30V19H27Z",
	"M10 10H13V8H18V7H21V8H26V10H29V18H25V16H22V14H21V12H20V10H19V12H18V14H17V16H14V18H10Z",
	"M10 6H14V10H10ZM25 6H29V10H25ZM12 13H15V12H18V13H21V12H24V13H27V17H25V19H14V17H12Z",
	"M10 8H14V10H16V14H13V17H9V14H10ZM17 7H22V9H24V12H20V10H17ZM24 16H29V19H27V20H24Z",
	"M9 13H11V12H17V13H22V12H28V13H30V16H28V17H24V18H22V16H17V18H15V17H11V16H9Z",
];

// Draw on the same integer grid in the character sheet and at the campfire.
function Weapon({ type, tier }: { type: Hero["class"]; tier: number }) {
	const gear = equipment[tier];
	const blade = tier === 0 ? "#b3bbd1" : gear.color;
	const shine = tier === 0 ? "#eff7ff" : gear.light;
	if (type === "mage") return <>
		<path fill={ink} d="M4 37V14H2V11H1V7H3V5H4V3H7V5H9V7H11V12H9V14H7V37Z" />
		<path fill={gear.dark} d="M5 36V13H3V10H2V8H3V9H5V11H7V9H9V8H10V11H8V13H6V36Z" />
		<path fill={gear.color} d="M5 35V15H6V35ZM2 9H3V11H5V12H7V11H9V9H10V12H8V13H7V14H4V12H2Z" />
		<path fill={tier === 4 ? "#80fff9" : "#d78bff"} d="M4 6H5V4H6V5H7V6H8V9H7V10H5V9H4Z" />
		<path fill="#fff" d="M5 6H6V8H5Z" />
		{tier > 1 && <path fill={gear.light} d="M1 4H2V7H1ZM9 3H10V6H9ZM4 15H7V16H4ZM4 18H7V19H4Z" />}
	</>;
	if (type === "ranger") return <>
		<path fill={ink} d="M9 11H11V15H9V17H7V20H5V26H7V29H9V31H11V35H9V33H7V31H5V29H3V26H2V20H3V17H5V15H7V13H9Z" />
		<path fill={gear.color} d="M9 12H10V14H8V16H6V19H4V27H6V30H8V32H10V34H9V32H7V30H5V28H4V26H3V20H4V18H5V16H7V14H9Z" />
		<path fill={gear.light} d="M10 14H11V32H10ZM3 20H5V21H3ZM3 25H5V26H3Z" />
		{tier > 1 && <path fill={gear.color} d="M3 17H5V20H1V15H2V16H3ZM3 29H5V26H1V31H2V30H3Z" />}
	</>;
	if (type === "rogue") return <g>
		<path fill={ink} d="M3 32V28H1V24H3V16H4V14H5V12H7V14H8V24H10V28H8V32Z"/>
		<path fill={blade} d="M4 25V16H5V14H6V15H7V25Z"/>
		<path fill={shine} d="M5 15H6V23H5Z"/>
		<path fill={gear.color} d="M2 25H9V27H7V31H4V27H2Z"/>
		<path fill={gear.dark} d="M4 27H6V30H4Z"/>
	</g>;
	return <g>
		<path fill={ink} d="M4 30V26H1V22H3V11H4V9H5V7H7V9H8V11H9V22H11V26H8V30H7V32H4Z" />
		<path fill={blade} d="M4 23V11H5V10H6V9H7V11H8V23Z" />
		<path fill={shine} d="M4 22V12H5V10H6V20H5V22Z" />
		<path fill={gear.color} d="M2 23H10V25H7V26H5V25H2ZM5 27H7V30H5Z" />
		<path fill={gear.light} d="M2 23H5V24H2ZM6 23H7V25H6Z" />
		{tier > 1 && <path fill={gear.color} d="M1 20H2V21H4V24H2V23H1ZM11 20H10V21H8V24H10V23H11Z" />}
		{tier > 2 && <path fill={gear.dark} d="M6 17H7V22H6ZM6 13H7V15H6Z" />}
	</g>;
}

function Head({ hero, tier, fireside }: { hero: Hero; tier: number; fireside: boolean }) {
	const fur = furColors[hero.skin], pattern = markingColors[hero.hair_color];
	const gear = equipment[tier], cloth = outfitColors[hero.outfit];
	return <g>
		<path fill={fur} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M9 14H10V3H12V4H13V5H14V6H15V7H24V6H25V5H26V4H27V3H29V14H30V19H28V21H25V22H14V21H11V19H9Z"/>
		<path fill="#fa8493" d="M11 5H12V6H13V7H14V9H12V11H11ZM28 5H27V6H26V7H25V9H27V11H28Z"/>
		<path fill={pattern} d={markings[hero.hair]}/>
		{hero.hair === 4 && <path fill="#fff1d2" d="M12 9H15V8H17V11H16V13H13V11H12ZM23 13H26V11H28V15H23ZM12 18H16V21H12Z"/>}
		<path fill="#52203b35" d="M9 18H11V19H14V20H25V19H28V18H30V19H28V21H25V22H14V21H11V19H9Z"/>
		<path fill={fur} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M10 14H8V13H7V16H8V17H7V18H9V20H12V17H10ZM29 14H31V13H32V16H31V17H32V18H30V20H27V17H29Z"/>
		{/* Cool occlusion on the far cheek and below the ear; a warm rim faces the fire. */}
		<path fill="#38235755" d="M10 7H14V8H18V10H17V11H16V12H14V15H13V17H15V19H11V18H9V16H10Z"/>
		<path fill="#4a24414d" d="M10 13H12V16H14V17H12V18H9V17H8V15H10Z"/>
		<path fill="#ffe69655" d="M21 8H24V7H26V9H25V11H23V12H21Z"/>
		<path fill="#34204c66" d="M10 3H11V10H13V12H12V15H10V16H8V15H7V13H8V14H10ZM8 17H12V18H15V20H18V22H14V21H11V20H9V18H8ZM12 5H13V6H14V7H16V9H14V8H13V7H12Z"/>
		<path fill="#28183966" d="M9 18H11V19H13V20H15V21H11V20H9ZM10 10H11V14H10Z"/>
		<path fill="#fff5" d="M16 7H23V8H16ZM25 6H26V7H25ZM26 5H27V6H26ZM27 4H28V5H27ZM30 14H32V15H30Z"/>
		<path fill="#a0425f" d="M11 6H12V8H13V9H12V10H11ZM27 6H28V10H27V9H26V8H27Z"/>
		<path fill={fireside ? "#ffda83" : "#fff3d280"} d="M28 3H29V14H28ZM29 13H31V15H29ZM31 15H32V16H31ZM29 18H30V20H29ZM25 20H28V21H25Z"/>
		{fireside && <path className="fire-rim" fill="#ffb238" d="M29 5H30V13H29ZM30 12H32V13H30ZM32 13H33V16H32ZM30 18H31V20H30ZM28 20H30V21H28ZM25 21H28V22H25Z"/>}
		<g transform={fireside ? "translate(1 0)" : undefined}>
			{[13,22].map(x => <g key={x} transform={`translate(${x} 13)`}>
				<path fill="#43224166" d="M0 0V-1H4V0H5V2H4V1H0Z"/>
				<path fill={ink} d="M0 2H4V3H0Z"/>
				<g className="hero-eye">
					<path fill={ink} d="M0 0H4V5H0Z"/>
					<path fill={eyeColors[hero.eyes]} d="M0 2H1V4H3V2H4V5H0Z"/>
					<path fill="#fff8" d="M1 4H3V5H1Z"/>
					<path fill="white" d="M1 0H2V2H1Z"/>
				</g>
			</g>)}
			<path fill="#fff1d2" d="M15 18H17V17H22V18H24V20H22V22H17V20H15Z"/>
			<path fill="#c89588" d="M15 19H16V20H15ZM17 21H22V22H17ZM23 19H24V20H23Z"/>
			<path fill="#e17174" d="M18 17H21V18H18Z"/>
			<path fill={ink} d="M19 18H20V19H22V20H20V19H19V20H17V19H19Z"/>
		</g>
		<path fill="#ff9298" d="M11 17H13V18H11ZM27 17H29V18H27Z"/>
		<path fill="#f3dcc3" d="M5 16H9V17H5ZM9 17H11V18H9ZM6 20H9V21H6ZM9 19H12V20H9ZM30 16H34V17H30ZM28 17H30V18H28ZM27 19H30V20H27ZM30 20H33V21H30Z"/>
		{hero.class === "mage" && <g>
			<path fill={cloth} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M12 9H15V6H17V4H19V2H23V3H25V5H22V7H24V9H27V11H12Z"/>
			<path fill={gear.light} d="M15 8H24V9H15ZM19 5H21V7H19Z"/>
		</g>}
		{hero.class === "ranger" && <path fill={cloth} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M12 10V9H15V7H18V6H21V7H24V9H27V10H22V9H17V10Z"/>}
		{hero.class === "rogue" && <path fill={cloth} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M10 10H29V12H10ZM9 10H7V8H5V6H8V8H10V11H8V12H5V11H7V10Z"/>}
		{(tier > 0 || hero.class !== "knight") && <path fill="#261b4077" d="M10 11H17V12H22V11H29V13H22V12H17V13H10Z"/>}
		{tier >= 1 && <path fill={gear.color} d="M10 10H16V11H23V10H29V12H10Z"/>}
		{tier >= 2 && <path fill={gear.light} d="M10 9H12V10H14V11H10ZM29 9H27V10H25V11H29ZM18 10H21V12H18Z"/>}
		{tier >= 3 && <><path fill={gear.color} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M13 7H15V9H18V6H19V5H20V6H21V9H24V7H26V11H13Z"/><path fill={gear.light} d="M14 8H15V10H19V7H20V10H25V11H14Z"/><path fill={tier===4 ? "#61ffea" : "#e94367"} d="M19 9H20V11H19Z"/></>}
	</g>;
}

interface SpriteProps {
	hero: Hero;
	tier: number;
	size?: number;
	portrait?: boolean;
	fireside?: boolean;
}

export default memo(function HeroSprite({ hero, tier, size = 40, portrait = false, fireside = false }: SpriteProps) {
	const gear = equipment[tier], cloth = outfitColors[hero.outfit];
	const fur = furColors[hero.skin], pattern = markingColors[hero.hair_color];
	const head = <Head hero={hero} tier={tier} fireside={fireside} />;
	if (portrait) return <svg aria-hidden="true" className="hero-sprite" width={size} height={size} viewBox="5 -1 29 29" shapeRendering="crispEdges">
		<path fill={cloth} stroke={ink} strokeWidth="2" d="M10 28V25H13V21H26V25H29V28Z"/>
		<path fill={gear.light} d="M18 24H21V27H18Z"/>
		{head}
	</svg>;

	return <svg aria-hidden="true" className={`hero-sprite${fireside ? " fireside" : ""}`} width={size} height={size} viewBox="0 0 48 48" shapeRendering="crispEdges">
		{fireside && <path fill="#080519cc" d="M-19 41H-10V40H0V39H11V41H29V45H2V44H-13V43H-19Z"/>}
		<path fill="#08061acc" d="M0 43H4V42H12V41H34V42H38V43H41V46H36V47H5V46H0Z"/>
		<path fill="#070516" d="M4 44H38V46H4Z"/>
		{tier === 4 && <path className="aura" fill={gear.light} d="M9 5H10V10H9ZM7 7H12V8H7ZM42 8H43V13H42ZM40 10H45V11H40ZM38 2H40V4H38ZM4 24H6V26H4ZM42 34H44V36H42Z"/>}

		{/* Gear rides behind the shoulder, leaving both forepaws on the ground. */}
		<g transform="translate(3 3)">
			<Weapon type={hero.class} tier={tier}/>
			{hero.class === "rogue" && <g transform="translate(6 -3)"><Weapon type={hero.class} tier={tier}/></g>}
		</g>

		{/* The back slopes down into a folded haunch, not a human waist. */}
		<path fill={fur} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M8 41V34H10V31H12V28H15V25H18V21H33V25H35V29H36V36H34V41H30V44H12V43H10V41Z"/>
		<path fill="#321e4955" d="M10 36H14V32H19V28H21V25H33V31H34V39H31V43H14V42H10Z"/>
		<path fill={cloth} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M10 33V30H12V27H15V24H18V21H24V28H22V31H19V33H16V35H12V34H9V33Z"/>
		<path fill="#21153866" d="M11 32H14V29H17V26H19V25H22V29H19V32H16V34H12V33H11Z"/>
		<path fill={gear.light} d="M10 32H12V30H14V28H16V26H18V25H19V27H17V29H15V31H13V33H10Z"/>
		<path fill={fur} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M9 40V35H11V33H14V32H18V33H20V35H21V40H23V44H12V43H10V40Z"/>
		<path fill={pattern} d="M10 36H16V37H12V38H10ZM13 33H16V34H18V35H14V34H13ZM10 39H14V40H10Z"/>
		<path fill="#fff4" d="M11 35H13V34H16V33H14V34H11ZM17 34H19V35H17Z"/>
		<path fill="#27174077" d="M9 35H13V36H12V38H14V39H18V37H20V40H21V42H10V40H9Z"/>
		<path fill="#27174099" d="M10 33H16V34H19V35H14V34H10ZM16 39H20V41H16Z"/>

		{/* Long forelegs and two soft paws, with a little space between them. */}
		{[22,31].map(x => <g key={x} transform={`translate(${x} 0)`}>
			<path fill={fur} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M0 32H5V39H6V41H7V44H6V45H0V44H-1V41H0Z"/>
			<path fill={pattern} d="M0 34H4V35H0ZM0 37H3V38H0Z"/>
			<path fill="#301b4877" d="M0 32H5V35H3V36H2V39H1V41H0Z"/>
			<path fill="#fff1d7" d="M0 41H1V40H5V41H6V42H7V44H6V45H0V44H-1V42H0Z"/>
			<path fill="#ac8092" d="M-1 42H0V44H6V45H0V44H-1ZM1 43H2V44H1ZM4 43H5V44H4Z"/>
			<path fill="#fff" d="M1 41H4V42H1Z"/>
			{fireside && <path fill="#ffd47e" d="M4 35H5V40H4ZM5 41H6V42H5ZM6 42H7V44H6Z"/>}
		</g>)}

		{/* Chest ruff and collar. */}
		<path fill="#fff1d7" stroke={ink} strokeWidth="2" paintOrder="stroke" d="M20 26H34V28H36V31H35V33H33V35H31V37H29V39H27V37H25V35H23V33H21V31H19V29H20Z"/>
		<path fill="#d9afa2" d="M20 29H23V31H25V33H27V36H29V38H27V37H25V35H23V33H21V31H20ZM32 31H34V32H32V34H30V33H31V32H32Z"/>
		<path fill="#724866" d="M20 28H34V30H32V32H31V33H30V34H26V33H25V32H23V31H21V30H20Z"/>
		<path fill="#fffdfa" d="M31 33H32V34H31ZM27 35H30V36H27Z"/>
		<path fill={cloth} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M17 23H35V27H33V28H31V29H24V28H20V27H17Z"/>
		<path fill="#27164099" d="M17 24H35V26H32V27H24V26H20V27H17Z"/>
		<path fill="#fff5" d="M31 27H33V28H31ZM33 26H35V27H33Z"/>
		<path fill={gear.color} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M26 28H30V29H31V32H30V33H26V32H25V29H26Z"/>
		<path fill={gear.light} d="M26 29H29V30H27V31H26Z"/>
		<path fill={gear.dark} d="M27 31H30V32H27Z"/>
		{tier >= 1 && <g>
			<path fill={gear.color} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M14 28V25H16V23H20V25H22V30H20V32H17V31H15V30H13V28Z"/>
			<path fill={gear.dark} d="M14 28H17V29H20V28H22V30H20V31H17V30H14Z"/>
			<path fill={gear.light} d="M15 26H17V24H20V25H18V26H16V28H15Z"/>
			{tier >= 2 && <path fill={gear.light} d="M16 28H18V27H20V28H19V30H18V29H16Z"/>}
		</g>}
		{hero.class === "knight" && <g transform="translate(8 23)">
			<path fill={gear.color} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M0 1H4V0H8V1H12V8H10V10H8V12H4V10H2V8H0Z"/>
			<path fill={cloth} d="M1 2H11V7H9V9H7V10H5V9H3V7H1Z"/>
			<path fill={gear.light} d="M5 3H7V9H5ZM3 5H9V7H3Z"/>
			<path fill="#24194266" d="M0 2H2V6H4V8H6V11H4V10H2V8H0Z"/>
			<path fill={gear.light} d="M8 1H12V2H8ZM11 2H12V6H11Z"/>
		</g>}

		{/* Ringed tail curls forward around the resting hind paws. */}
		<g className="cat-tail">
			<path fill={fur} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M17 40H10V39H8V36H7V33H5V32H3V33H2V39H3V42H5V44H9V45H18V44H20V41H17Z"/>
			<path fill={pattern} d="M2 36H8V38H2ZM4 41H8V43H6V44H5V42H4ZM11 40H14V45H11Z"/>
			<path fill="#fff1d7" d="M16 40H17V41H20V44H18V45H16Z"/>
			<path fill="#fff6" d="M3 33H5V34H3ZM4 39H6V40H4ZM9 40H16V41H9Z"/>
			<path fill="#31194277" d="M2 34H3V38H4V40H6V42H10V43H18V44H9V43H5V42H3V39H2Z"/>
			<path fill="#26173799" d="M5 43H9V44H18V45H9V44H5Z"/>
		</g>
		<g transform="translate(8 3)">
			<g className="cat-head">{head}</g>
		</g>
	</svg>;
});
