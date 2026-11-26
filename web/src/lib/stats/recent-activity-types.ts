/** Mirrors internal/stats/recent_types.go. Keep field names and nullability in sync. */
export interface RecentTotals {
	active_seconds: number;
	session_count: number;
	books: number;
	active_days: number;
}

export interface RecentSummary extends RecentTotals {
	avg_active_day_seconds: number;
	previous: RecentTotals;
	delta_percent: number | null;
}

export interface RecentBook {
	book_id: number;
	title: string;
	authors: string[];
	cover_url: string | null;
	last_read: string;
	last_session_at: number;
	active_seconds: number;
	session_count: number;
	pages_turned: number | null;
	progress_start: number | null;
	progress_end: number | null;
	latest_percentage: number | null;
}

export interface RecentDailyBook {
	book_id: number;
	active_seconds: number;
}

export interface RecentDaily {
	date: string;
	active_seconds: number;
	session_count: number;
	books: RecentDailyBook[];
}

export interface RecentCurrent {
	book_id: number;
	title: string;
	authors: string[];
	cover_url: string | null;
	last_read: string | null;
	last_session_at: number | null;
}

export interface RecentRhythm {
	avg_session_seconds: number;
	longest_session_seconds: number;
	sessions_per_active_day: number | null;
	most_read_day: { date: string; active_seconds: number } | null;
	focus_percent: number | null;
	weekly: { week_start: string; book_id: number; active_seconds: number }[];
}

export type RecentMilestoneKind = 'finished' | 'started' | 'returned' | 'progress';

export interface RecentMilestone {
	kind: RecentMilestoneKind;
	book_id: number;
	title: string;
	at: number;
	date: string;
	active_seconds?: number;
	days?: number;
	gap_days?: number;
	percentage?: number;
}

export interface RecentBookWeek {
	week_start: string;
	active_seconds: number;
	session_count: number;
}

export interface RecentBookProgress {
	recorded_on: string;
	percentage: number;
}

export interface RecentBookResponse {
	book_id: number;
	title: string;
	authors: string[];
	cover_url: string | null;
	from: string;
	to: string;
	timezone: string;
	days: number;
	active_seconds: number;
	session_count: number;
	last_read: string | null;
	last_session_at: number | null;
	latest_percentage: number | null;
	weekly: RecentBookWeek[];
	progress: RecentBookProgress[];
	progress_per_hour: number | null;
	estimated_completion_on: string | null;
}

export interface RecentResponse {
	from: string;
	to: string;
	timezone: string;
	days: number;
	summary: RecentSummary;
	books: RecentBook[];
	daily: RecentDaily[];
	current: RecentCurrent[];
	rhythm: RecentRhythm;
	milestones: RecentMilestone[];
}
