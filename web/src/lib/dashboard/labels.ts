import * as m from '#lib/paraglide/messages.js';
import type { DashboardSection } from './layout.js';

export function sectionLabel(id: DashboardSection): string {
	switch (id) {
		case 'continue_reading': return m['ux5.section.continue_reading']();
		case 'recently_added': return m['ux5.section.recently_added']();
		case 'read': return m['ux5.section.read']();
		case 'want_to_read': return m['ux5.section.want_to_read']();
	}
}
