import { redirect } from '@sveltejs/kit';
import type { PageLoad } from './$types';

// Reading history is folded into the Reading dashboard.
export const load: PageLoad = () => {
	redirect(307, '/stats/reading');
};
