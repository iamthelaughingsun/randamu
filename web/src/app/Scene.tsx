import { memo, useLayoutEffect, useRef, type ReactNode } from "react";
import { Pencil } from "lucide-react";
import { classes, gearTier } from "./hero";
import { useHero } from "./HeroState";
import HeroSprite from "./HeroSprite";
import { paint, type Theme } from "./landscape";
import Pixel from "./Pixel";

// Four deliberately different flame silhouettes, one visible at a time.
const flames = [
	"M6 24V20H5V16H7V18H9V12H11V9H13V12H15V8H14V3H16V5H18V9H20V14H21V17H23V12H25V18H26V23H24V26H8V24Z",
	"M7 25V22H5V19H7V15H9V10H10V14H12V17H13V12H15V8H17V6H19V3H20V8H18V11H19V15H21V18H23V15H24V18H26V22H25V24H23V26H9V25Z",
	"M6 23V17H8V20H10V16H11V12H13V7H12V5H14V7H16V10H18V15H20V12H22V9H23V15H25V19H27V22H25V25H23V26H9V25H7V23Z",
	"M6 24V20H5V14H6V16H8V18H10V13H12V14H13V9H15V5H17V2H18V7H17V10H19V12H20V18H22V15H23V12H24V17H26V23H24V25H22V26H8V24Z",
];

function Campfire() {
	return <div className="fire" aria-hidden="true">
		<svg viewBox="0 0 32 32" shapeRendering="crispEdges">
			<path fill="#151122" d="M1 27H4V25H9V26H23V25H28V27H31V30H26V32H6V30H1Z"/>
			<path fill="#6b5063" d="M2 27H7V29H2ZM26 27H30V29H26ZM7 29H12V31H7ZM20 29H25V31H20Z"/>
			<path fill="#ffa15e" d="M3 27H6V28H3ZM26 27H29V28H26ZM8 29H11V30H8ZM21 29H24V30H21Z"/>
			<path fill="#9f3522" d="M6 25H25V28H6Z"/>
			{flames.map((outline, i) => <g key={i} className="flame-frame" style={{ animationDelay: `${i * .115}s` }}>
				<path fill="#ff5428" d={outline}/>
				<g transform={i % 2 ? "translate(32 0) scale(-1 1)" : undefined}>
					<path fill="#ff9426" d="M8 24V19H10V21H11V16H13V18H14V14H16V10H17V14H18V17H20V21H22V18H23V23H22V26H9V24Z" />
					<path fill="#ffdc51" d="M10 24V22H12V19H13V21H15V17H16V14H17V19H19V22H21V25H19V26H11V24Z" />
					<path fill="#fffacc" d={i < 2 ? "M13 26V23H15V20H17V22H18V24H19V26Z" : "M12 26V24H14V22H16V21H17V23H18V26Z"} />
				</g>
			</g>)}
			<path fill="#4b2432" d="M4 23H9V24H13V25H19V24H23V23H27V28H23V29H18V31H13V29H9V28H4Z"/>
			<path fill="#b75228" d="M5 24H9V25H13V26H18V27H12V26H8V28H5ZM22 25H26V27H22Z"/>
			<path fill="#ffab45" d="M6 24H9V25H6ZM9 25H13V26H9ZM13 26H16V27H13ZM17 26H21V27H17ZM21 25H24V26H21ZM24 24H27V25H24Z"/>
			<path fill="#f06432" d="M15 28H19V29H15ZM10 27H12V28H10ZM24 26H25V27H24Z"/>
		</svg>
		{[8, 24, 39, 49, 56, 70, 87].map((x, i) => <i key={x} style={{ left: `${x}%`, animationDelay: `${-i * .43}s` }} />)}
	</div>;
}

function Camp() {
	const { hero, level, created, open } = useHero();
	return <button className="camp" type="button" aria-label={created ? `Изменить персонажа: ${hero.name}` : "Создать персонажа"} onClick={open}>
		<svg aria-hidden="true" className="camp-log" viewBox="0 0 36 11" shapeRendering="crispEdges">
			<path fill="#171328" d="M0 4H2V2H31V3H34V9H31V11H2V9H0Z" />
			<path fill="#522c3d" d="M2 4H32V9H2Z"/><path fill="#94503b" d="M4 3H30V4H4ZM9 5H21V6H9ZM23 7H32V8H23Z" />
			<path fill="#bb694c" d="M3 3H7V5H8V8H6V9H3V8H2V5H3Z"/><path fill="#713639" d="M3 5H6V7H5V6H4V8H3Z"/>
			<path fill="#efa063" d="M8 3H13V4H8ZM23 3H31V4H23Z" />
		</svg>
		<HeroSprite hero={hero} tier={gearTier(level)} seated />
		<Campfire />
		<span className="camp-label">{created ? <><b className="truncate">{hero.name}</b> · {classes[hero.class].title} · Ур. {level}</> : "Создать героя"}<Pencil size={12}/></span>
	</button>;
}

export default memo(function Scene({ theme, children }: { theme: Theme; children?: ReactNode }) {
	const canvas = useRef<HTMLCanvasElement>(null);
	useLayoutEffect(() => {
		const el = canvas.current!;
		const observer = new ResizeObserver(([{ contentRect: { width, height } }]) => {
			if (height && width) paint(el, theme, width / height);
		});
		observer.observe(el);
		return () => observer.disconnect();
	}, [theme]);

	return <div className="scene">
		<canvas ref={canvas} aria-hidden="true" />
		<div className="stars" aria-hidden="true">
			{[[9, 15], [21, 21], [35, 29], [43, 10], [50, 37], [62, 23], [79, 10], [89, 27]].map(([x, y], i) => (
				<i key={x} style={{ left: `${x}%`, top: `${y}%`, animationDelay: `${-.63 * i}s` }}><Pixel name="star" size={i % 3 === 1 ? 14 : 9} /></i>
			))}
		</div>
		{children ?? <Camp />}
	</div>;
});
