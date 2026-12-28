export type Face = "neutral" | "sleepy" | "annoyed" | "crying" | "surprised" | "blushing" | "happy" | "embarrassed" | "sobbing";

export function Avatar({ size, face = "neutral" }: { size: number; face?: Face }) {
	return <img className="mascot" src={`/assets/girl/${face}.webp`} width={size} height={size} alt="" aria-hidden="true" />;
}
