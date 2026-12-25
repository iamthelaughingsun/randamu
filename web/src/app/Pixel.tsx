const sprites = {
	search: <>
		<path fill="#96caff" d="M4 1h6v1h2v2h1v5h-1v2h-2v1H4v-1H2V9H1V4h1V2h2z" />
		<path fill="#3e4c79" d="M4 3h6v1h1v5h-1v1H4V9H3V4h1z" />
		<path fill="#d5faff" d="M4 4h3v1H5v2H4z" />
		<path fill="#a199ee" d="M10 11h3v1h1v1h1v3h-2v-1h-1v-1h-1v-1h-1z" />
	</>,
	folder: <>
		<path fill="#cd7b51" d="M1 3h6v1h2v1h6v9H1z" />
		<path fill="#ffd782" d="M1 2h5v1h2v1h6v1H8V4H1zM1 6h14v7H1z" />
		<path fill="#fff0ad" d="M2 5h11v1h1v1H2z" />
		<path fill="#f2a85b" d="M1 7h1v5h12V7h1v6H1z" />
	</>,
	key: <>
		<path fill="#348d89" d="M9 2h5v2h1v5h-2v2H9v-1H8v2H6v2H4v2H1v-4h2v-2h2V8h2V4h2z" />
		<path fill="#80e3bf" fillRule="evenodd" d="M9 1h5v2h1v5h-2v1H9V8H8v2H6v2H4v2H1v-3h2V9h2V7h2V3h2zM10 3v3h3V3z" />
		<path fill="#d4ffe2" d="M8 3h1v3H8zM9 1h4v1H9zM3 9h2v1H3z" />
	</>,
	terminal: <>
		<path fill="#a793fa" d="M2 2h12v1h1v10h-1v1H2v-1H1V3h1z" />
		<path fill="#433863" d="M2 5h12v8H2z" />
		<path fill="#e2d9ff" d="M3 3h1v1H3zM5 3h1v1H5zM4 7h1v1h1v1h1v1H6v1H5v1H4v-2h1V9H4zM8 11h4v1H8z" />
	</>,
	chat: <path fill="currentColor" fillRule="evenodd" d="M2 2h12v1h1v8h-1v1H8v1H6v1H3v-2H2v-1H1V3h1zM3 4v6h2v2h1v-1h1v-1h6V4z" />,
	palette: <>
		<path fill="#dbb9fb" d="M5 1h6v1h2v2h2v6h-1v1h-4v1h1v2h-1v1H5v-1H3v-2H1V5h1V3h3z" />
		<path fill="#935cbd" d="M1 9h1v2h2v2h2v1h5v1H5v-1H3v-2H1zM10 10h4v1h-4z" />
		<path fill="#ec677d" d="M3 6h3v3H3z"/><path fill="#fff3a4" d="M6 3h3v3H6z"/><path fill="#51bb94" d="M10 5h3v3h-3z"/><path fill="#7465dc" d="M5 10h2v2H5z"/>
	</>,
	slides: <>
		<path fill="#ffb278" d="M1 2h14v2h-1v7H9v2h2v1H5v-1h2v-2H2V4H1z" />
		<path fill="#713f53" d="M3 4h10v6H3z" />
		<path fill="#ffbd83" d="M4 7h1v2H4zM6 6h1v3H6zM8 5h1v4H8zM10 7h2v1h-2z" />
	</>,
	code: <path fill="#89bcff" d="M4 4h1v2H4v1H3v2h1v1h1v2H3v-1H2v-1H1V6h1V5h2zM12 4h-1v2h1v1h1v2h-1v1h-1v2h2v-1h1v-1h1V6h-1V5h-2zM9 2h2v3h-1v3H9v3H8v3H6v-3h1V8h1V5h1z" />,
	report: <>
		<path fill="#fa95b5" d="M3 1h7v1h1v1h1v1h1v11H3z" />
		<path fill="#9c557f" d="M9 1h1v3h3v1H9zM5 7h6v1H5zM5 9h6v1H5zM5 11h4v1H5z" />
		<path fill="#ffe3ea" d="M4 2h4v1H5v3H4z" />
	</>,
	sheet: <>
		<path fill="#8ae0ae" d="M1 2h14v12H1z" />
		<path fill="#33655a" d="M2 6h3v3H2zM6 6h3v3H6zM10 6h4v3h-4zM2 10h3v3H2zM6 10h3v3H6zM10 10h4v3h-4z" />
		<path fill="#d6ffe0" d="M2 3h12v1H2z" />
	</>,
	sword: <>
		<path fill="#8f80e2" d="M4 10V9H5V8H6V7H7V6H8V5H9V4H10V3H11V2H15V6H14V7H13V8H12V9H11V10H10V11H9V12H7V13H6V14H5V15H1V13H2V12H3V11H4Z"/>
		<path fill="#d0bcff" d="M5 10V9H6V8H7V7H8V6H9V5H10V4H11V3H12V2H15V4H14V5H13V6H12V7H11V8H10V9H9V10H8V11H6V10Z"/>
		<path fill="#fff3ff" d="M6 9V8H7V7H8V6H9V5H10V4H11V3H12V2H14V3H13V4H12V5H11V6H10V7H9V8H8V9Z"/>
		<path fill="#ffcb71" d="M2 7H4V8H5V9H6V10H7V11H8V12H9V14H7V13H6V12H5V11H4V10H3V9H2ZM1 13H3V15H1Z"/>
	</>,
	bolt: <path fill="currentColor" d="M8 1h5v2h-2v2h-1v2h3v2h-2v2H9v2H7v2H5v-3h1V9H3V7h1V5h2V3h2z"/>,
	star: <path fill="currentColor" d="M7 1h2v4h2v2h4v2h-4v2H9v4H7v-4H5V9H1V7h4V5h2z"/>,
};

export type IconName = keyof typeof sprites;

export default function Pixel({ name, size = 20 }: { name: IconName; size?: number }) {
	return <svg aria-hidden="true" width={size} height={size} viewBox="0 0 16 16" shapeRendering="crispEdges">{sprites[name]}</svg>;
}
