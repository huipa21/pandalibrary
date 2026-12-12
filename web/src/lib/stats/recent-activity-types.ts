/** Mirrors internal/stats/section_types.go. Keep field names and nullability in sync. */
export interface RecentTotals {
	active_seconds: number;
	session_count: number;
	books: number;
	active_days: number;
}

export interface RecentSummary extends RecentTotals {
	avg_active_day_seconds: number;
	previous: RecentTotals;
}

export interface RecentBook {
	book_id: number;
	title: string;
	cover_url: string | null;
	last_read: string;
	last_session_at: number;
	active_seconds: number;
	session_count: number;
	active_days: number;
	previous_active_seconds: number;
}

export interface RecentDailyBook {
	book_id: number;
	active_seconds: number;
}

export interface RecentDaily {
	date: string;
	active_seconds: number;
	books: RecentDailyBook[];
}

export interface SectionResponse {
	year: number;
	/** 0 = the whole year (All). */
	month: number;
	from: string;
	to: string;
	timezone: string;
	summary: RecentSummary;
	books: RecentBook[];
	daily: RecentDaily[];
	/** Active seconds per weekday, Monday first. */
	weekdays: number[];
	/** Active seconds per hour of day, 0-23. */
	hours: number[];
}
