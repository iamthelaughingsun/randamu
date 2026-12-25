type Mood = "idle" | "busy" | "happy" | "error";

export default function Mascot({ size = 40, mood = "idle" }: { size?: number; mood?: Mood }) {
	return (
		<svg aria-hidden="true" className={`mascot mascot-${mood}`} width={size} height={size} viewBox="0 0 32 32" shapeRendering="crispEdges">
			<g fill="var(--sprite-outline)">
				<path d="M5 3h5v2h2v3h8V5h2V3h5v5h-3v2h3v3h2v4h2v6h-3v2h-4v4h-6v-3h-4v3H8v-4H4v-2H1v-6h2v-4h2v-3h3V8H5z" />
				<path fill="var(--sprite-shade)" d="M6 4h3v2h2v4H9V7H6zM26 4h-3v2h-2v4h2V7h3zM4 16h24v2h2v4h-3v2h-4v4h-4v-3h-6v3H9v-4H5v-2H2v-4h2z" />
				<path fill="var(--accent)" d="M6 4h3v2H6zM23 4h3v2h-3zM9 9h14v2h3v3h2v6h-2v2h-3v1H9v-1H6v-2H4v-6h2v-3h3zM2 18h2v2H2zM28 18h2v2h-2zM9 25h3v2H9zM20 25h3v2h-3z" />
				<path fill="var(--sprite-light)" d="M6 4h2v1H6zM23 4h2v1h-2zM9 9h14v1H11v1H9zM6 11h3v2H7v1H6zM4 14h2v3H4zM23 11h2v1h-2z" />
				<g fill="#221936" className={mood === "idle" ? "blinking" : ""}>
					{mood === "happy" ? <path d="M9 16h1v-2h3v2h1v2h-2v-2h-1v2H9zM18 16h1v-2h3v2h1v2h-2v-2h-1v2h-2z" /> : mood === "error" ? <path d="M9 14h1v1h2v1h1v1h-1v1h-2v1H9v-2h2v-1H9zM23 14h-1v1h-2v1h-1v1h1v1h2v1h1v-2h-2v-1h2z" /> : <>
						<path d="M10 14h3v5h-3zM19 14h3v5h-3z" />
						<path fill="#fff" d="M10 14h1v1h-1zM19 14h1v1h-1z" />
					</>}
				</g>
				<path fill="#ff91b8" d="M7 19h3v2H7zM22 19h3v2h-3z" />
				<path d={mood === "error" ? "M15 19h2v1h-2z" : mood === "busy" ? "M15 19h2v2h-2z" : "M14 18h1v1h2v-1h1v2h-4z"} />
			</g>
		</svg>
	);
}
