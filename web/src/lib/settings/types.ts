import type { Locale } from '#lib/paraglide/runtime.js';

export interface ProfileUser {
	id: number;
	username: string;
	display_name: string;
	email: string;
	role: string;
	locale: Locale;
	must_change_password: boolean;
}
