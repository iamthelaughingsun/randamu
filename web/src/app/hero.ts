export const classes = {
	knight: { title: "Рыцарь", weapon: "Меч и щит", attack: 6, defense: 9, agility: 3 },
	mage: { title: "Маг", weapon: "Посох", attack: 10, defense: 3, agility: 5 },
	ranger: { title: "Следопыт", weapon: "Длинный лук", attack: 7, defense: 4, agility: 7 },
	rogue: { title: "Разбойник", weapon: "Два кинжала", attack: 6, defense: 3, agility: 9 },
};

export interface Hero {
	name: string;
	class: keyof typeof classes;
	skin: number;
	hair: number;
	hair_color: number;
	outfit: number;
	eyes: number;
}

export const haircuts = ["Вихры", "Длинные", "Хвост", "Кудри", "Ирокез", "Пучки"];
export const skinColors = ["#ffe1cb", "#fbc29a", "#d79366", "#b16b4b", "#8c513b", "#663b35"];
export const hairColors = ["#423858", "#884433", "#e57848", "#ffca65", "#e1e2f6", "#ba8bff", "#60bdb6", "#ee7eaa"];
export const outfitColors = ["#9780ff", "#e15a6a", "#ff9550", "#edc345", "#50ba82", "#40c7d8", "#568df8", "#ea82cf"];
export const eyeColors = ["#835335", "#4e8efe", "#30aa91", "#9558ea", "#ef894d", "#454961"];
export const starter: Hero = { name: "Искра", class: "knight", skin: 1, hair: 0, hair_color: 3, outfit: 0, eyes: 2 };

export const equipment = [
	{ level: 1, title: "Путник", color: "#ce9564", light: "#ffe2ab", dark: "#824738", bonus: 0 },
	{ level: 2, title: "Медь", color: "#ee855c", light: "#ffe9a7", dark: "#9b4443", bonus: 3 },
	{ level: 4, title: "Серебро", color: "#a3c4e6", light: "#f3ffff", dark: "#546d9f", bonus: 7 },
	{ level: 7, title: "Золото", color: "#ffc648", light: "#fffbbb", dark: "#b2622f", bonus: 13 },
	{ level: 11, title: "Астрал", color: "#aa8dff", light: "#baffff", dark: "#6041c2", bonus: 21 },
];

export function gearTier(level: number) {
	const next = equipment.findIndex(gear => gear.level > level);
	return (next < 0 ? equipment.length : next) - 1;
}

export function randomHero(): Hero {
	const names = ["Руна", "Соль", "Флинт", "Нова", "Рин", "Ветер", "Оникс", "Кай", "Ива", "Астра"];
	const pick = (items: unknown[]) => Math.floor(Math.random() * items.length);
	const types = Object.keys(classes) as Hero["class"][];
	return {
		name: names[pick(names)], class: types[pick(types)], hair: pick(haircuts),
		hair_color: pick(hairColors), skin: pick(skinColors), outfit: pick(outfitColors), eyes: pick(eyeColors),
	};
}
