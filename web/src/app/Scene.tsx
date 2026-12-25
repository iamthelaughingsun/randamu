import { useLayoutEffect, useRef, useState } from "react";
import { paint, type Theme } from "./landscape";
import Mascot from "./Mascot";
import Pixel from "./Pixel";

export default function Scene({ theme }: { theme: Theme }) {
	const canvas = useRef<HTMLCanvasElement>(null);
	const [happy, setHappy] = useState(false);
	useLayoutEffect(() => {
		const el = canvas.current!;
		const observer = new ResizeObserver(([{ contentRect: { width, height } }]) => {
			if (height && width) paint(el, theme, width / height);
		});
		observer.observe(el);
		return () => observer.disconnect();
	}, [theme]);

	return (
		<div className="scene">
			<canvas ref={canvas} aria-hidden="true" />
			<div className="stars" aria-hidden="true">
				{[[9, 15], [21, 21], [35, 29], [43, 10], [50, 37], [62, 23], [79, 10], [89, 27]].map(([x, y], i) => (
					<i key={x} style={{ left: `${x}%`, top: `${y}%`, animationDelay: `${-.63 * i}s` }}><Pixel name="star" size={i % 3 === 1 ? 14 : 9} /></i>
				))}
			</div>
			<button className="companion" type="button" aria-label="Поприветствовать Рандаму" aria-pressed={happy} onClick={() => setHappy(!happy)}>
				<Mascot mood={happy ? "happy" : "idle"} size={112} />
				<span className="greeting">Привет!</span>
			</button>
		</div>
	);
}
