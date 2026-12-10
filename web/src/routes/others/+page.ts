import { redirect } from '@sveltejs/kit';
import type { PageLoad } from './$types';

// Others opens on its first tab; the tabs themselves live in the layout.
export const load: PageLoad = () => {
	redirect(307, '/others/wordbooks');
};
