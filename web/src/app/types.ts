import type { Hero } from "./hero";

export interface User {
	character: Hero | null;
	hero_level: number;
	id: string;
	email: string;
	name: string;
	rank: string;
	created_at: string;
	telegram_id?: number;
}

export interface ClientKey {
	id: string;
	user_id: string;
	name: string;
	prefix: string;
	created_at: string;
	revoked_at?: string;
	rpm: number;
	rpd: number;
	daily_tokens: number;
	monthly_tokens: number;
	requests_today: number;
	tokens_today: number;
	tokens_this_month: number;
}

export interface Provider {
	id: string;
	name: string;
	kind: "gemini" | "openai";
	description: string;
	default_daily_tokens: number;
}

export interface UpstreamKey {
	id: string;
	provider_id: string;
	provider_name: string;
	provider_kind: string;
	email?: string;
	label: string;
	fingerprint: string;
	status: "active" | "disabled" | "invalid";
	last_error?: string;
	total_requests: number;
	daily_tokens: number;
	tokens_today: number;
	capacity_today: number;
	created_at: string;
}

export interface Entitlement {
	rank: string;
	contributed_keys: number;
	capacity_today: number;
	entitlement_today: number;
	used_today: number;
	remaining_today: number;
	unlimited: boolean;
}
