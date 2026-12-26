export type IconName = "search" | "folder" | "key" | "terminal" | "chat" | "palette" | "slides" | "code" | "report" | "sheet" | "sword" | "bolt" | "star" | "history";

export default function Pixel({ name, size = 20 }: { name: IconName; size?: number }) {
	const src = `/assets/pixel/${name}.png`;
	if (name === "chat" || name === "bolt" || name === "star" || name === "history") {
		return <span aria-hidden="true" className="pixel-icon" style={{
			width: size, height: name === "history" ? size * 19 / 24 : size,
			backgroundColor: "currentColor", mask: `url(${src}) center / 100% 100% no-repeat`,
		}} />;
	}
	return <img alt="" className="pixel-icon" src={src} width={size} height={size} />;
}
