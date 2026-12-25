export default function Mascot({ className = "" }: { className?: string }) {
	return (
		<picture>
			<source media="(prefers-reduced-motion: reduce)" srcSet="/assets/mascot-apple-static.webp" />
			<img className={className} src="/assets/mascot-idle.webp" alt="" aria-hidden="true" />
		</picture>
	);
}
