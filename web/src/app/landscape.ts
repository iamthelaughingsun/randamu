// Ordered from the night sky down to the near bank. All coordinates are in
// sprite pixels: the horizon stays level even in very narrow Telegram windows.
const colors = {
	dusk: {
		sky: ["#13152f", "#302768", "#69469a", "#c16db0", "#ffab98", "#ffce99"],
		cloud: ["#8453a5", "#cc73b3", "#ff9bb5"],
		moon: "#fff0c4", glow: "#ffb683", star: "#ffe7ca", window: "#ffb665",
		peaks: ["#ba6eaa", "#9156a2", "#60438e", "#402e70", "#2c2255"],
		water: ["#ec91b7", "#a367b4", "#7153a5", "#493a87"],
		land: ["#35295f", "#231e47", "#191731", "#11111e"],
		grass: ["#59418c", "#9462c2", "#e08dbf"],
	},
	forest: {
		sky: ["#0e2031", "#16435a", "#227485", "#55b59d", "#a7d69e", "#ffe699"],
		cloud: ["#368a8d", "#61b997", "#d2da8a"],
		moon: "#fff9c8", glow: "#b0ffd5", star: "#d6ffef", window: "#ffca73",
		peaks: ["#559b93", "#377a81", "#2b5b69", "#184355", "#11323e"],
		water: ["#a2d9a1", "#59b69d", "#248190", "#195974"],
		land: ["#1b4754", "#123340", "#0c242c", "#0b181e"],
		grass: ["#27716c", "#49a286", "#dce885"],
	},
	ember: {
		sky: ["#291933", "#582445", "#a03d54", "#e46a52", "#ffa955", "#ffe19a"],
		cloud: ["#aa4555", "#de5553", "#ffc166"],
		moon: "#fff3c1", glow: "#ff9e43", star: "#fff1c8", window: "#ffe587",
		peaks: ["#bd5451", "#9e4053", "#6e3049", "#50203c", "#371b35"],
		water: ["#fda15b", "#e47050", "#b04755", "#763457"],
		land: ["#47223c", "#311c31", "#291828", "#1c131c"],
		grass: ["#8a3542", "#cf5954", "#ffab67"],
	},
};

export type Theme = keyof typeof colors;
export const themes: Record<Theme, string> = { dusk: "Сумерки", forest: "Тайга", ember: "Янтарь" };

export function paint(canvas: HTMLCanvasElement, theme: Theme, width: number, height: number, closeup: boolean) {
	const c = canvas.getContext("2d", { alpha: false });
	if (!c) return;
	const p = colors[theme];
	// Crop at the scene edges instead of stretching the pixel grid to fit.
	const zoom = Math.max(1, Math.min(Math.round(height / (closeup ? 82 : 146)),
		Math.floor(width / (closeup ? 54 : 94)), Math.floor(height / (closeup ? 65 : 112))));
	const w = Math.max(168, Math.ceil(width / zoom));
	const rows = Math.ceil(height / zoom);
	const ground = Math.round(rows * .835);
	const offset = ground - 121;
	const h = rows - offset;
	const left = Math.floor((width - w * zoom) / 2);
	const scene = canvas.parentElement!;
	scene.style.setProperty("--px", `${zoom}px`);
	scene.style.setProperty("--cx", `${left + Math.floor(w / 2) * zoom}px`);
	scene.style.setProperty("--ground", `${ground * zoom}px`);
	canvas.width = w;
	canvas.height = rows;
	canvas.style.width = `${w * zoom}px`;
	canvas.style.height = `${rows * zoom}px`;
	canvas.style.left = `${left}px`;
	c.translate(0, offset);
	let seed = 8145;
	const random = () => (seed = seed * 16807 % 2147483647) / 2147483647;
	const rand = (max: number) => Math.floor(random() * max);
	const rect = (x: number, y: number, width: number, height: number, color: string) => {
		c.fillStyle = color;
		c.fillRect(Math.round(x), Math.round(y), Math.round(width), Math.round(height));
	};
	function bands(y: number, height: number, palette: string[]) {
		const gradient = c!.createLinearGradient(0, y, 0, y + height);
		palette.forEach((color, i) => gradient.addColorStop(i / (palette.length - 1), color));
		c!.fillStyle = gradient;
		c!.fillRect(0, y, w, height);
	}
	function glow(x: number, y: number, radius: number, color: string) {
		const gradient = c!.createRadialGradient(x, y, 0, x, y, radius);
		gradient.addColorStop(0, color + "80");
		gradient.addColorStop(1, color + "00");
		c!.fillStyle = gradient;
		c!.fillRect(x - radius, y - radius, radius * 2, radius * 2);
	}
	if (offset > 0) rect(0, -offset, w, offset, p.sky[0]);
	bands(0, 94, p.sky);
	for (let i = 0; i < w * .62; i++) {
		const x = rand(w), y = rand(57 + Math.max(0, offset)) - Math.max(0, offset);
		rect(x, y, 1, 1, p.star + ["45", "88", "bb", "ff"][rand(4)]);
		if (i % 19 === 0) {
			rect(x - 1, y, 3, 1, p.star + "88");
			rect(x, y - 2, 1, 5, p.star + "88");
		}
	}
	for (const [pos, y] of [[.28, 27], [.57, 14], [.89, 39]]) {
		for (let i = 0; i < 10; i++) rect(pos * w + i * 2, y - i, 2, 1, p.star + (245 - i * 24).toString(16));
	}
	const moon = Math.round(.723 * w);
	const moonY = Math.max(32, 17 - offset);
	glow(moon, moonY, 34, p.glow);
	for (let y = -14; y <= 14; y++) {
		const edge = Math.round(Math.sqrt(210 - y * y));
		const cut = Math.round(Math.sqrt(Math.max(0, 182 - (y + 6) ** 2)));
		const end = cut ? Math.min(edge, 6 - cut) : edge;
		if (end >= -edge) rect(moon - edge, moonY + y, end + edge + 1, 1, p.moon);
	}

	// Long flat bases and clusters of stair-stepped cumulus silhouettes.
	function cloud(x: number, y: number, size: number) {
		const n = Math.round(size / 2);
		for (let j = 0; j < n; j++) {
			const a = random() - .5, radius = (1 - 2 * Math.abs(a)) * size * .15 + 1;
			const top = Math.floor(radius * (.5 + random()));
			for (let k = 0; k < top; k++) {
				const span = radius * Math.sqrt(1 - (k / top) ** 2) * 1.5;
				rect(x + a * size - span, y - k, span * 2, 1, p.cloud[0]);
			}
		}
		for (let i = 0; i < n; i++) {
			const v = rand(5);
			rect(x + (random() - .6) * size, y + 2 - v, 2 + rand(size / 4), 1, p.cloud[v <= 1 ? 2 : 1]);
		}
	}
	cloud(.04 * w, 46, 83);
	cloud(.28 * w, 56, 49);
	cloud(.96 * w, 50, 93);
	cloud(.65 * w, 59, 39);
	for (let i = 0; i < w / 20; i++) {
		rect(rand(w), 55 + rand(21), 3 + rand(34), 1 + rand(2), p.cloud[2] + "99");
	}

	const horizon = 93;
	// The broken, lit side of each ridge faces the valley.
	function ridge(nodes: number[][], layer: number) {
		let noise = 0;
		for (let i = 1; i < nodes.length; i++) {
			const [a, u] = nodes[i - 1], [b, v] = nodes[i];
			const lit = (u < v) === (a < .5);
			for (let x = Math.round(a * w); x < Math.round(b * w); x++) {
				noise = noise * .81 + random() * 2 - 1;
				const y = Math.round(u + (v - u) * (x / w - a) / (b - a) + noise);
				rect(x, y, 1, horizon - y, p.peaks[layer]);
				if (lit) {
					const height = Math.min(horizon - y, Math.ceil((horizon - y) * (.2 + .12 * Math.sin(x / 3)) + rand(3)));
					rect(x, y, 1, height, p.peaks[layer - 1]);
					if (y < 69 && layer <= 2) rect(x, y, 1, 1 + rand(4), p.cloud[2]);
				}
			}
		}
	}
	ridge([[0, 69], [.19, 53], [.31, 78], [.39, 67], [.5, 85], [.61, 71], [.65, 77], [.79, 56], [1, 77]], 1);
	ridge([[0, 55], [.12, 72], [.23, 60], [.25, 65], [.27, 63], [.37, 83], [.41, 79], [.51, 91], [.68, 74], [.72, 76], [.84, 55], [.93, 73], [1, 61]], 2);
	ridge([[0, 58], [.24, 79], [.3, 76], [.43, 91], [.53, 93], [.61, 87], [.66, 87], [.8, 71], [1, 57]], 3);
	bands(horizon, 35, p.water);
	for (let i = 0; i < w * .92; i++) {
		const x = rand(w), y = rand(34);
		const light = Math.abs(x - moon) < rand(10 + y) || Math.abs(x - w / 2) < rand(23);
		rect(x, horizon + y, 1 + rand(8), 1, light ? p.moon + "99" : p.peaks[rand(4)] + "aa");
	}

	function pine(x: number, y: number, height: number, color: string) {
		const top = y - height;
		rect(x, top, height > 28 ? 2 : 1, height, color);
		for (let i = 3; i < height * .87; i++) {
			const spread = Math.max(1, Math.round(i * (.1 + .15 * ((i % 7) / 7))));
			for (const dir of [-1, 1]) {
				const reach = rand(spread / 2) + spread;
				for (let k = 0; k <= reach; k++) {
					rect(x + dir * k, top + i + k * .5 + rand(2), 1, 1 + rand(3), color);
				}
			}
		}
	}
	for (const side of [-1, 1]) {
		const X = (x: number) => side === -1 ? x : w - x;
		for (let layer = 0; layer < 2; layer++) {
			const length = w * ((side === -1 ? .4 : .37) - layer * .08);
			const base = horizon + 3 + layer * 9;
			const col = p.land[layer];
			for (let d = 0; d < length; d++) {
				const x = X(d), height = 1 - d / length;
				const y = base - Math.round(height * (17 + layer * 5) + Math.sin(d / 10) * 2);
				rect(x, y, 1, base - y + 1, col);
				if (rand(3) === 0) pine(x, y + 1, 3 + rand(7 + layer * 15) * height, col);
				if (d > length * .59 && rand(3) === 0) {
					rect(x, base - rand(5) - 1, 1, 1, p.window);
					rect(x, base + 2 + rand(3), 1, 1, p.window + "88");
				}
			}
			rect(side === -1 ? 0 : w - length - 6, base, length + 6, 1, col);
		}
		for (let i = 0; i < w * .22; i += 4) {
			pine(X(i), 115, (1 - i / (.25 * w)) * (31 + rand(33)), p.land[2]);
		}
		pine(X(w * .062), 114, side === -1 ? 59 : 81, p.land[3]);
		pine(X(w * .101), 114, side === -1 ? 45 : 59, p.land[3]);
	}

	// A small power line descends to the village on the left shore.
	const wire = p.land[3];
	const pole = Math.round(w * .155);
	function cable(start: number, length: number, y: number, drop: number, sag: number) {
		let last = y;
		for (let x = 1; x <= length; x++) {
			const t = x / length;
			const next = Math.round(y + drop * t + sag * Math.sin(t * Math.PI));
			rect(start + x - 1, Math.min(last, next), 1, Math.max(1, Math.abs(next - last)), wire);
			last = next;
		}
	}
	cable(0, pole, 16, 30, 10);
	cable(0, pole, 21, 30, 12);
	rect(pole - 1, 39, 3, 73, wire);
	for (const y of [45, 50]) {
		rect(pole - 8, y, 17, 2, wire);
		for (const x of [-7, -4, 4, 7]) rect(pole + x, y - 2, 1, 3, wire);
	}
	cable(pole + 1, Math.round(w * .13), 45, 39, 6);
	rect(pole + w * .13, 81, 2, 19, wire);
	rect(pole + w * .13 - 3, 84, 8, 1, wire);
	rect(pole, 55, 7, 2, wire);
	rect(pole + 4, 57, 3, 2, p.window);
	glow(pole + 5, 59, 9, p.window);

	let bumps = 0;
	for (let x = 0; x < w; x++) {
		const distance = Math.abs(2 * x / w - 1);
		bumps = bumps * .9 + random() - .5;
		const y = Math.round(126 - 28 * distance ** 2 + bumps + Math.sin(x / 13));
		rect(x, y, 1, h - y, p.land[3]);
		rect(x, y, 1, rand(4), p.land[1]);
		if (distance > .18 && rand(2)) {
			const stalk = 1 + rand(5);
			rect(x, y - stalk, 1, stalk, p.land[2]);
			rect(x - 1, y - stalk + 1, 1, 2, p.grass[0]);
			if (rand(4) === 0) rect(x, y - stalk, 2, 1, p.grass[rand(3)]);
			if (rand(9) === 0) rect(x, y - stalk - rand(10), 1, 1, p.window);
		}
	}
	// A level patch of ground for the camp with two stepped edges.
	for (let i = -54; i < 54; i++) {
		const x = Math.floor(w / 2) + i;
		const y = 121 + Math.max(0, Math.floor((Math.abs(i) - 36) / 6));
		rect(x, y, 1, 13, p.land[3]);
		rect(x, y, 1, 3 + rand(3), p.land[1]);
		rect(x, y, 1, rand(3) + 1, p.grass[0]);
		if (rand(3)) rect(x, y, 1, 1, p.grass[1]);
	}
	if (!closeup) {
		const fire = Math.floor(w / 2) + 24;
		glow(fire, 114, 30, "#ff752e");
		for (let i = -29; i <= 29; i++) {
			const span = 6 - Math.floor(Math.abs(i) / 5);
			rect(fire + i, 123, 1, span, "#f86b2433");
			if (rand(3)) rect(fire + i, 122 + rand(span), 1, 1, "#ffb45455");
		}
	}
}
