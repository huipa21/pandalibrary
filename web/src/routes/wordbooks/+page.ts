import { redirect } from '@sveltejs/kit';
import type { PageLoad } from './$types';

// Wordbooks moved under Others; keep old links and their selected wordbook.
export const load: PageLoad = ({ url }) => {
	redirect(307, `/others/wordbooks${url.search}`);
};
