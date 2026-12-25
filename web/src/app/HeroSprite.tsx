import { memo } from "react";
import { equipment, eyeColors, hairColors, outfitColors, skinColors, type Hero } from "./hero";

const ink = "#20172e";
const hairShapes = [
	"M9 16V10H7V8H11V5H15V3H20V5H24V4H28V8H30V13H28V16H26V12H22V10H21V13H16V14H13V16Z",
	"M9 19V9H11V6H14V4H24V6H27V8H29V20H26V14H23V12H20V9H18V12H16V13H13V19Z",
	"M9 16V10H11V7H14V5H23V6H26V9H29V15H26V12H21V11H19V12H16V14H13V17H11V16Z",
	"M8 16V14H7V10H9V7H11V5H15V3H20V4H24V5H27V8H30V13H29V17H26V14H24V11H22V13H18V11H15V14H13V17H10V16Z",
	"M9 14V9H13V7H14V4H17V1H22V3H25V6H28V9H27V12H22V10H21V12H17V10H15V12H12V15Z",
	"M9 15V9H11V7H14V5H24V7H27V9H29V15H26V13H24V11H23V13H20V11H19V13H15V11H14V15Z",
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
	return <g transform={type === "rogue" ? "translate(1 10) scale(0.82 0.65)" : ""}>
		<path fill={ink} d="M4 30V26H1V22H3V11H4V9H5V7H7V9H8V11H9V22H11V26H8V30H7V32H4Z" />
		<path fill={blade} d="M4 23V11H5V10H6V9H7V11H8V23Z" />
		<path fill={shine} d="M4 22V12H5V10H6V20H5V22Z" />
		<path fill={gear.color} d="M2 23H10V25H7V26H5V25H2ZM5 27H7V30H5Z" />
		<path fill={gear.light} d="M2 23H5V24H2ZM6 23H7V25H6Z" />
		{tier > 1 && <path fill={gear.color} d="M1 20H2V21H4V24H2V23H1ZM11 20H10V21H8V24H10V23H11Z" />}
		{tier > 2 && <path fill={gear.dark} d="M6 17H7V22H6ZM6 13H7V15H6Z" />}
	</g>;
}

function Head({ hero, tier, seated }: { hero: Hero; tier: number; seated: boolean }) {
	const hair = hairColors[hero.hair_color], skin = skinColors[hero.skin], cloth = outfitColors[hero.outfit];
	const gear = equipment[tier];
	const locks = hero.hair === 1;
	return <g>
		{locks && <path fill={hair} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M10 12H28V19H29V23H30V25H9V22H8V19H10Z" />}
		{hero.hair === 2 && <><path fill={hair} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M5 17V10H6V7H8V5H13V9H10V15H8V18H6V17Z" /><path fill={cloth} d="M10 6H13V9H10Z"/></>}
		{hero.hair === 5 && [7,24].map(x => <g key={x} transform={`translate(${x} 3)`}>
			<path fill={hair} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M0 2H2V0H6V2H7V6H5V7H1V6H0Z"/><path fill="#fff6" d="M1 2H4V3H1Z"/>
		</g>)}
		<path fill={ink} d="M10 12H12V9H27V12H28V15H30V19H27V21H25V23H14V22H12V20H10V19H8V15H10Z" />
		<path fill={skin} d="M11 14H13V10H26V13H27V16H29V18H26V20H24V22H15V21H13V19H11V18H9V16H11Z" />
		<path fill="#571e4940" d="M11 14H14V20H16V21H23V22H15V21H13V19H11V18H9V16H11ZM15 11H25V13H15Z" />
		<path fill="#ff718788" d="M13 18H16V19H13ZM24 18H27V19H24Z" />
		<g>
			{[15,22].map(x => <g className="hero-eye" key={x}>
				<rect fill={ink} x={x} y={14} width={3} height={4}/><rect x={x + 1} y={16} width={2} height={2} fill={eyeColors[hero.eyes]}/>
				<rect fill="white" x={x + (seated ? 2 : 1)} y={14} width={1} height={1}/>
			</g>)}
			<path fill="#783d54" d="M19 19H21V20H19Z" />
		</g>
		<path d={hairShapes[hero.hair]} fill={hair} stroke={ink} strokeWidth="2" paintOrder="stroke" />
		<path fill="#fff5" d={hero.hair===4 ? "M17 4H19V2H22V4H20V6H17Z" : "M12 8H15V7H19V8H16V9H12ZM20 7H22V8H20Z"} />
		<path fill="#35193655" d="M10 12H13V15H10ZM14 10H17V12H14ZM24 9H27V11H24Z" />
		{hero.class === "rogue" && <path fill={cloth} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M13 19H17V18H23V19H27V21H25V23H15V22H13Z" />}
		{hero.class === "mage" && <>
			<path fill={cloth} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M6 10V9H10V7H12V5H14V3H16V2H14V1H21V3H23V5H25V8H27V9H31V11H8V10Z" />
			<path fill="#20193e66" d="M14 1H19V3H21V5H22V7H19V9H26V10H31V11H8V10H12V9H16V7H18V5H17V3H14Z" />
			<path fill={gear.light} d="M11 8H26V9H11ZM20 7H22V10H20Z" />
		</>}
		{hero.class === "ranger" && <path fill={cloth} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M9 14V8H11V6H15V4H20V3H23V4H26V6H28V9H29V15H27V10H25V8H22V7H15V9H12V12H11V14Z" />}
		{hero.class === "knight" && <path fill={gear.color} d="M10 12H13V14H10ZM26 12H28V15H26Z" />}
		{tier >= 1 && <path fill={gear.color} d="M10 9H16V10H23V9H28V11H23V12H16V11H10Z" />}
		{tier >= 2 && <path fill={gear.light} d="M9 7H11V9H13V11H9ZM29 7H27V9H25V11H29ZM18 10H21V12H18Z" />}
		{tier >= 3 && <><path fill={gear.color} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M12 6H14V8H17V6H18V4H21V6H22V8H25V6H27V11H12Z"/><path fill={gear.light} d="M13 7H14V9H18V7H19V6H20V9H26V10H13Z" /><path fill={tier===4 ? "#61ffea" : "#e94367"} d="M19 8H21V11H19Z" /></>}
	</g>;
}

interface SpriteProps {
	hero: Hero;
	tier: number;
	size?: number;
	portrait?: boolean;
	seated?: boolean;
}

export default memo(function HeroSprite({ hero, tier, size = 40, portrait = false, seated = false }: SpriteProps) {
	const gear = equipment[tier], cloth = outfitColors[hero.outfit], skin = skinColors[hero.skin];
	const armor = tier ? gear.color : cloth;
	const mage = hero.class === "mage";
	return <svg aria-hidden="true" className={`hero-sprite${seated ? " seated" : ""}`} width={size} height={size} viewBox={portrait ? "6 1 26 26" : "0 0 40 40"} shapeRendering="crispEdges">
		{!portrait && <>
			{tier === 4 && <path className="aura" fill={gear.light} d="M4 4H5V7H4ZM3 5H6V6H3ZM34 8H35V13H34ZM32 10H37V11H32ZM30 2H32V4H30ZM1 30H3V32H1ZM35 34H37V36H35Z" />}
			<path fill={cloth} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M14 21H25V26H27V31H29V34H31V36H21V35H14V37H5V35H7V31H10V26H14Z" />
			<path fill="#23154677" d="M14 22H24V27H26V33H28V35H16V34H10V36H5V35H9V31H11V27H14Z" />
			{tier >= 2 && <path fill={gear.color} d="M6 35H10V33H12V35H10V36H6ZM26 33H28V34H30V35H26Z"/>}
			{!seated && <>
				<path fill={ink} d="M13 29H25V36H27V40H20V34H18V40H11V36H13Z" />
				<path fill={gear.dark} d="M14 32H17V39H12V37H14ZM21 32H24V37H26V39H21Z" />
				<path fill={gear.color} d="M13 34H17V36H13ZM21 34H25V36H21Z"/>
			</>}
			<Weapon type={hero.class} tier={tier} />
			{hero.class === "rogue" && !seated && <g transform="translate(38 0) scale(-1 1)"><Weapon type={hero.class} tier={tier}/></g>}
		</>}
		<g transform={seated ? "translate(0 3)" : undefined}>
			<g className="hero-torso">
				<path fill={armor} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M13 22H25V23H28V27H26V29H25V32H13V29H12V27H10V23H13Z" />
				<path fill="#17153255" d="M10 25H12V26H14V24H16V28H23V24H25V27H27V28H24V31H13V27H10Z" />
				<path fill={cloth} d="M13 21H25V24H22V25H18V24H13ZM13 29H25V31H13Z" />
				<path fill={gear.light} d="M11 23H14V24H11ZM25 23H28V24H25ZM18 29H21V31H18ZM19 24H21V26H19Z" />
				{tier >= 1 && <path fill={gear.light} d="M15 25H17V27H22V25H24V28H15Z" />}
				{tier >= 2 && <path fill={gear.color} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M9 25V22H11V21H14V24H13V25ZM25 24V21H28V22H30V25H27V24Z" />}
				{tier >= 3 && <path fill={gear.light} d="M8 20H10V21H12V23H9V22H8ZM31 20H29V21H27V23H30V22H31Z" />}
				{mage && <path fill={cloth} d="M14 30H24V32H25V34H27V36H12V34H13V32H14Z"/>}
				<Head hero={hero} tier={tier} seated={seated} />
			</g>
		</g>
		{seated ? <>
			<path fill={ink} d="M14 33H22V30H29V32H31V35H35V39H30V40H22V37H16V36H14Z" />
			<path fill={gear.dark} d="M15 33H20V32H25V34H27V36H29V39H24V36H20V35H15ZM26 31H28V33H30V36H34V38H31V37H29V35H27V33H26Z" />
			<path fill={gear.color} d="M24 35H27V36H24ZM29 34H31V35H29Z" />
			<path fill={cloth} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M11 27H14V30H17V31H21V34H15V33H12V31H11ZM25 28H28V27H31V30H29V31H25Z" />
			<path fill={skin} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M20 30H24V33H20ZM30 26H33V29H30Z" />
			<path fill="#ffca74" d="M32 26H33V29H32ZM23 30H24V33H23Z"/>
		</> : <>
			<path fill={skin} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M6 26H11V29H6ZM27 26H31V29H27Z" />
		</>}
		{!portrait && hero.class === "knight" && <g transform={seated ? "translate(-18 2)" : undefined}>
			<path fill={gear.color} stroke={ink} strokeWidth="2" paintOrder="stroke" d="M26 25H29V24H33V25H36V32H34V34H32V35H30V34H28V32H26Z" />
			<path fill={cloth} d="M27 26H30V25H32V26H35V31H33V33H29V31H27Z" />
			<path fill={gear.light} d="M30 26H32V32H30ZM28 28H34V30H28Z" />
		</g>}
	</svg>;
});
