export interface User {
	id: string;
	email: string;
	name: string;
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
