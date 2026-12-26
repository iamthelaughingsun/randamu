export const themes = { dusk: "Сумерки", forest: "Тайга", ember: "Янтарь" };
export type Theme = keyof typeof themes;

// Each panorama has the same landing point as the character and campfire.
// Crop on whole pixels rather than resampling the mountains on every resize.
const cards = [168, 240, 336, 464, 640, 928];
const camps = [...cards, 1440, 2400];

export function placeLandscape(scene: HTMLElement, theme: Theme, width: number, height: number, closeup: boolean) {
	const zoom = Math.max(1, Math.min(Math.round(height / (closeup ? 82 : 146)),
		Math.floor(width / (closeup ? 54 : 94)), Math.floor(height / (closeup ? 65 : 112))));
	const widths = closeup ? cards : camps;
	const columns = widths.find(w => w * zoom >= width) ?? widths[widths.length - 1];
	const rows = closeup ? 145 : 220;
	const ground = Math.round(Math.ceil(height / zoom) * .835) * zoom;
	const left = Math.floor((width - columns * zoom) / 2);
	const top = ground - Math.round(rows * .835) * zoom;
	scene.style.setProperty("--px", `${zoom}px`);
	scene.style.setProperty("--cx", `${left + columns * zoom / 2}px`);
	scene.style.setProperty("--ground", `${ground}px`);
	scene.style.backgroundImage = `url(/assets/pixel/${theme}-${closeup ? "card" : "camp"}-${columns}.png)`;
	scene.style.backgroundPosition = `${left}px ${top}px`;
	scene.style.backgroundSize = `${columns * zoom}px ${rows * zoom}px`;
}
