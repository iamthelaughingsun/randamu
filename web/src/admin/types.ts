export interface PoolStats {
	active: number;
	disabled: number;
	invalid: number;
}

export interface Stats {
	users: number;
	client_keys: number;
	providers: number;
	pool: PoolStats;
	requests_last_24h: number;
	errors_last_24h: number;
}

export interface Provider {
	id: string;
	name: string;
	kind: "gemini" | "openai";
	base_url: string;
	path_prefix: string;
	description: string;
	enabled: boolean;
	default_daily_tokens: number;
	created_at: string;
	updated_at: string;
}

export interface UpstreamKey {
	id: string;
	provider_id: string;
	owner_user_id?: string;
	label: string;
	fingerprint: string;
	status: "active" | "disabled" | "invalid";
	cooldown_until?: string;
	last_used_at?: string;
	last_error?: string;
	consecutive_failures: number;
	total_requests: number;
	daily_tokens: number;
	created_at: string;
}

export interface User {
	id: string;
	email: string;
	name: string;
	rank: string;
	created_at: string;
	telegram_id?: number;
}

export interface ClientKeyLimits {
	rpm: number;
	rpd: number;
	daily_tokens: number;
	monthly_tokens: number;
}

export interface ClientKey extends ClientKeyLimits {
	id: string;
	user_id: string;
	name: string;
	prefix: string;
	created_at: string;
	revoked_at?: string;
}

export interface ClientKeyUsage extends ClientKeyLimits {
	requests_today: number;
	tokens_today: number;
	tokens_this_month: number;
}

export interface RequestLogEntry {
	id: number;
	request_id: string;
	client_key_id?: string;
	upstream_key_id?: string;
	provider_id?: string;
	method: string;
	path: string;
	model: string;
	status_code: number;
	upstream_status: number;
	attempts: number;
	latency_ms: number;
	prompt_tokens?: number;
	total_tokens?: number;
	error?: string;
	created_at: string;
}
