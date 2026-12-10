import { expect, test, type Locator, type Page } from '@playwright/test';

test.use({ serviceWorkers: 'block' });

const timestamp = '2026-11-04T00:00:00Z';
const customShelf = {
	id: 11, kind: 'private', owner_id: 1, name: 'Weekend reads', description: 'Picked for weekends.',
	created_by: 1, visible_book_count: 0, created_at: timestamp, updated_at: timestamp,
	mode: 'manual', system_key: null
};
const coverDefaults = {
	version: 1,
	phone: { size: 120, spacing: 8 },
	tablet: { size: 160, spacing: 12 },
	small_screen: { size: 208, spacing: 20 },
	large_screen: { size: 240, spacing: 24 }
};

interface MockState {
	locale: 'en' | 'zh';
}

async function mockApi(page: Page, state: MockState) {
	const unexpected: string[] = [];
	const viewer = { id: 1, username: 'admin', display_name: 'Admin', role: 'admin', locale: state.locale };
	await page.route((url) => url.pathname.startsWith('/api/v1/'), (route) => {
		const request = route.request();
		const url = new URL(request.url());
		const path = url.pathname.replace('/api/v1', '');
		if (path === '/book-cover' || path === '/admin/book-cover') return route.fulfill({ json: coverDefaults });

		if (path === '/setup') return route.fulfill({ json: { required: false } });
		if (path === '/auth/me') return route.fulfill({ json: { user: viewer } });
		if (path === '/me/capabilities') return route.fulfill({ json: {
			can_upload_public: true, personal_library_id: null, private_shelf_unlocked: false
		} });
		if (path === '/version') return route.fulfill({ json: {
			version: 'test', commit: 'test', commit_date: timestamp, dirty: false, release: null
		} });
		if (path === '/sync/pull') return route.fulfill({ json: {
			cursor: 0, user_books: [], reading_progress: [], highlights: [], bookmarks: [], user_settings: []
		} });
		if (path === '/me/settings') return route.fulfill({ json: { settings: [] } });
		if (path === '/me/profile') return route.fulfill({ json: { user: viewer } });
		if (path === '/me/app-passwords') return route.fulfill({ json: { app_passwords: [] } });
		if (path === '/me/notes') return route.fulfill({ json: { items: [], next_cursor: null, total: 0 } });
		if (path === '/wordbooks') return route.fulfill({ json: { wordbooks: [] } });
		if (path === '/admin/bookheap/items') return route.fulfill({ json: { items: [], next_cursor: null, total: 0 } });
		if (path === '/admin/bookheap/scan') return route.fulfill({ json: { scan: null } });
		if (path === '/admin/storage') return route.fulfill({ json: {
			report: {
				libraries: [],
				totals: {
					libraries: 0, books: 0, files: 0, bytes: 0, physical_bytes: 0,
					trashed_books: 0, trashed_files: 0, trashed_bytes: 0,
					staging_files: 0, staging_bytes: 0
				},
				public_heap: { items: 0, bytes: 0 },
				private_heap: [],
				disk: null
			},
			settings: { version: 1, max_books: 100, max_files: 0, max_bytes: 1073741824 }
		} });
		if (path === '/admin/users') return route.fulfill({ json: { items: [], next_cursor: null, total: 0 } });
		if (path === '/shelves') return route.fulfill({ json: { items: [customShelf], next_cursor: null } });
		if (path === '/shelves/11') return route.fulfill({ json: { shelf: customShelf } });
		if (path === '/shelves/11/books') return route.fulfill({ json: { items: [], next_cursor: null } });
		if (path.startsWith('/shelves/system/')) {
			if (path.endsWith('/books')) return route.fulfill({ json: { items: [], next_cursor: null } });
			const key = path.split('/').at(-1);
			return route.fulfill({ json: { shelf: {
				...customShelf, id: key === 'favorites' ? 12 : 13, name: key, system_key: key,
				description: null
			} } });
		}
		if (path === '/libraries/1') return route.fulfill({ json: { library: {
			id: 1, name: 'Fiction', slug: 'fiction', created_at: timestamp, updated_at: timestamp
		} } });
		if (path === '/books/count') return route.fulfill({ json: { count: 0 } });
		if (['/libraries', '/books', '/authors', '/series', '/tags'].includes(path) ||
			path.startsWith('/dashboard/sections/')) {
			return route.fulfill({ json: { items: [], next_cursor: null } });
		}
		if (path === '/stats/books') return route.fulfill({ json: {
			timezone: url.searchParams.get('timezone'), total_books: 0,
			added_over_time: [], publication_years: [], genres: [], languages: [], formats: [],
			page_counts: [], top_authors: [], largest_books: [], most_pages: []
		} });
		if (path === '/stats/reading/recent') return route.fulfill({ json: {
			unit: 'month', anchor: url.searchParams.get('anchor'), from: '', to: '',
			timezone: url.searchParams.get('timezone'),
			summary: { active_seconds: 0, session_count: 0, books: 0, active_days: 0, avg_active_day_seconds: 0,
				previous: { active_seconds: 0, session_count: 0, books: 0, active_days: 0 } },
			books: [], daily: [], current: []
		} });
		unexpected.push(`${request.method()} ${path}`);
		return route.fulfill({ status: 404, json: { title: 'Unexpected request', status: 404 } });
	});
	return unexpected;
}

async function openBookheap(page: Page) {
	await page.getByRole('banner').getByRole('button', { name: 'Open the Bookheap', exact: true }).click();
	const dialog = page.getByRole('dialog', { name: 'Bookheap', exact: true });
	await expect(dialog).toBeVisible();
	return dialog;
}

test('menu destinations keep accessible titles without repeated visible introductions', async ({ page }) => {
	test.setTimeout(90_000);
	const unexpected = await mockApi(page, { locale: 'en' });
	await page.setViewportSize({ width: 1600, height: 900 });
	const destinations = [
		{ path: '/', heading: 'Overview' },
		{ path: '/books', heading: 'All Books', description: 'Every book you can access, across all of your libraries.' },
		{ path: '/notes', heading: 'Annotations', description: 'Browse your reviews, comments and reader annotations.' },
		{ path: '/shelves', heading: 'All Collections', description: 'Organize books in your private collections across libraries.' },
		{ path: '/shelves/11', heading: 'Weekend reads' },
		{ path: '/shelves/system/unshelved', heading: 'Uncollected' },
		{ path: '/libraries', heading: 'All Libraries', description: 'Choose a library to browse its books.' },
		{ path: '/authors', heading: 'Authors' },
		{ path: '/series', heading: 'Series' },
		{ path: '/tags', heading: 'Tags' },
		{ path: '/read', heading: 'Choose a Book to Read', description: 'Choose an available format to open it in your browser.' },
		{ path: '/search', heading: 'Search', description: 'Find books by title, author, series, tag, or other details.' },
		{ path: '/admin', heading: 'Users', description: 'Create accounts, manage profiles, and control access for readers.' },
		{ path: '/admin/appearance', heading: 'Appearance' },
		{ path: '/admin/storage', heading: 'Storage' },
	];
	for (const destination of destinations) {
		await page.goto(destination.path);
		const main = page.getByRole('main');
		const heading = main.getByRole('heading', { name: destination.heading, level: 1, exact: true });
		await expect(heading).toHaveClass('sr-only');
		// Every destination opens with a card surface; admin panels use `panelClass` instead of `.card`.
		if (['/', '/notes', '/libraries', '/shelves', '/search', '/shelves/11', '/shelves/system/unshelved'].includes(destination.path)) {
			await expect(main.locator('.card').first()).toBeVisible();
		}
		if (destination.description) await expect(main.getByText(destination.description, { exact: true })).toHaveCount(0);
		if (destination.path === '/shelves') {
			await expect(page.getByRole('navigation', { name: 'Main navigation' })
				.getByRole('heading', { name: 'Collections', exact: true })).toBeVisible();
		} else if (destination.path === '/admin/appearance') {
			await expect(page.getByRole('navigation', { name: 'Administration sections' })
				.locator(`a[href="${destination.path}"]`)).toHaveAttribute('aria-current', 'page');
		} else if (destination.path === '/shelves/11') {
			await expect(page.getByRole('navigation', { name: 'Main navigation' }).locator('a[href="/shelves/11"]'))
				.toHaveAttribute('aria-current', 'page');
		} else if (['/', '/notes'].includes(destination.path)) {
			await expect(page.getByRole('navigation', { name: 'Main navigation' }).getByRole('link', { name: 'Dashboard', exact: true }))
				.toHaveAttribute('aria-current', 'page');
			await expect(page.getByRole('navigation', { name: 'Dashboard Sections' })
				.locator(`a[href="${destination.path}"]`)).toHaveAttribute('aria-current', 'page');
		} else {
			await expect(page.getByRole('navigation', { name: 'Main navigation' }).locator(`a[href="${destination.path}"]`)).toHaveCount(0);
		}
	}

	await page.goto('/stats');
	await expect(page).toHaveURL('/');
	await expect(page.getByRole('main').getByRole('heading', { name: 'Overview', level: 1, exact: true })).toHaveClass('sr-only');
	await page.goto('/stats/history');
	await expect(page).toHaveURL('/stats/reading');

	await page.goto('/books');
	await expect(page.getByRole('main').getByRole('heading', { name: 'Books', level: 2 })).toHaveClass('sr-only');
	await page.goto('/library/1');
	await expect(page.getByRole('main').locator('.card').first()).toBeVisible();
	await expect(page.getByRole('main').getByRole('heading', { name: 'Fiction', level: 1 })).toHaveClass('sr-only');
	await expect(page.getByRole('main').getByRole('heading', { name: 'Books', level: 2 })).toHaveClass('sr-only');
	expect(unexpected).toEqual([]);
});

test('Others opens Wordbooks, exposes both tabs and keeps the old wordbooks link', async ({ page }) => {
	const unexpected = await mockApi(page, { locale: 'en' });
	const sidebar = page.getByRole('navigation', { name: 'Main navigation' });
	await page.goto('/others');
	await expect(page).toHaveURL('/others/wordbooks');
	const tabs = page.getByRole('navigation', { name: 'Others Sections' });
	const wordbooks = tabs.getByRole('link', { name: /^Wordbooks/ });
	await expect(wordbooks).toHaveAttribute('aria-current', 'page');
	await expect(tabs.getByRole('link', { name: 'Trash', exact: true })).toHaveAttribute('href', '/others/trash');
	await expect(sidebar.getByRole('link', { name: 'Others', exact: true })).toHaveAttribute('aria-current', 'page');

	await page.goto('/wordbooks?id=5');
	await expect(page).toHaveURL('/others/wordbooks?id=5');
	await expect(wordbooks).toHaveAttribute('aria-current', 'page');
	expect(unexpected).toEqual([]);
});

test('shelf descriptions remain available without showing introductory text by default', async ({ page }) => {
	const unexpected = await mockApi(page, { locale: 'en' });
	await page.goto('/shelves/11');
	await expect(page.getByText('Picked for weekends.')).toBeHidden();
	const sidebar = page.getByRole('navigation', { name: 'Main navigation' });
	await sidebar.getByRole('button', { name: 'Collection Actions' }).click();
	await sidebar.getByRole('menuitem', { name: 'All Collections', exact: true }).click();
	await page.getByRole('main').getByRole('link', { name: 'Weekend reads', exact: true }).click();
	await expect(page.getByLabel('Description (Optional)')).toHaveValue('Picked for weekends.');
	expect(unexpected).toEqual([]);
});

async function expectGreenFocus(control: Locator) {
	await control.focus();
	await expect(control).toBeFocused();
	await expect(control).toHaveCSS('outline-style', 'solid');
	await expect(control).toHaveCSS('outline-width', '2px');
	await expect(control).toHaveCSS('outline-offset', '-2px');
	const style = await control.evaluate((element) => {
		const computed = getComputedStyle(element);
		const probe = document.createElement('span');
		probe.style.color = 'var(--shell-active)';
		element.after(probe);
		const green = getComputedStyle(probe).color;
		probe.remove();
		const rect = element.getBoundingClientRect();
		// The sticky header band must not paint over the top edge of the ring.
		const coveredBy = [rect.left + 3, rect.left + rect.width / 2, rect.right - 3]
			.map((x) => document.elementFromPoint(x, rect.top + 1))
			.filter((hit) => hit !== element)
			.map((hit) => hit?.tagName ?? 'none');
		const clippedBy: string[] = [];
		for (let parent = element.parentElement; parent; parent = parent.parentElement) {
			const bounds = parent.getBoundingClientRect();
			const parentStyle = getComputedStyle(parent);
			if (/(hidden|clip|auto|scroll)/.test(parentStyle.overflowX) &&
				(rect.left - 4 < bounds.left || rect.right + 4 > bounds.right)) {
				clippedBy.push(parent.tagName);
			}
			if (/(hidden|clip|auto|scroll)/.test(parentStyle.overflowY) &&
				(rect.top - 4 < bounds.top || rect.bottom + 4 > bounds.bottom)) {
				clippedBy.push(parent.tagName);
			}
		}
		return { color: computed.outlineColor, green, height: rect.height,
			radius: computed.borderRadius, border: computed.borderWidth, clippedBy, coveredBy };
	});
	expect(style.color).toBe(style.green);
	expect(style.height).toBe(36);
	expect(style.radius).toBe('6px');
	expect(style.border).toBe('1px');
	expect(style.clippedBy).toEqual([]);
	expect(style.coveredBy).toEqual([]);
}

for (const theme of ['light', 'dark'] as const) {
	for (const width of [375, 1440]) {
		test(`search and filter controls have complete green focus outlines in ${theme} at ${width}px`, async ({ page }) => {
			const unexpected = await mockApi(page, { locale: 'en' });
			await page.setViewportSize({ width, height: 900 });
			await page.emulateMedia({ colorScheme: theme });
			await page.goto('/notes');
			await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
			const main = page.getByRole('main');
			const hostURL = page.url();
			const heap = await openBookheap(page);
			const status = heap.getByRole('combobox', { name: 'Status', exact: true });
			await expect(status).toBeVisible();
			await expect(heap.getByText('Status', { exact: true })).toHaveCount(0);
			await expectGreenFocus(status);
			await expectGreenFocus(heap.getByRole('searchbox', { name: 'Search', exact: true }));
			await status.selectOption('ready');
			await expect(status).toHaveValue('ready');
			expect(page.url()).toBe(hostURL);
			await heap.getByTestId('bh4-dialog-close').click();
			await expect(heap).toHaveCount(0);

			await expect(main.getByRole('search', { name: 'Annotations Search' })).toBeVisible();
			const type = main.getByRole('combobox', { name: 'Annotation Type' });
			const search = main.getByRole('searchbox', { name: 'Search Annotations', exact: true });
			await expectGreenFocus(type);
			await type.press('Tab');
			await expect(search).toBeFocused();
			await expectGreenFocus(search);
			const dropdownBounds = await type.boundingBox();
			const searchBounds = await search.boundingBox();
			expect(dropdownBounds).not.toBeNull();
			expect(searchBounds).not.toBeNull();
			if (dropdownBounds && searchBounds) {
				expect(searchBounds.x >= dropdownBounds.x + dropdownBounds.width + 8 ||
					searchBounds.y >= dropdownBounds.y + dropdownBounds.height + 8).toBe(true);
			}
			await type.selectOption('review');
			await expect(page).toHaveURL(/kind=review/);

			await page.goto('/books');
			const filters = main.getByRole('combobox');
			await expect(filters).toHaveCount(4);
			for (const filter of await filters.all()) await expectGreenFocus(filter);
			expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
			expect(unexpected).toEqual([]);
		});
	}
}

test('the Bookheap dialog opens from the header without leaving the host page', async ({ page }) => {
	const unexpected = await mockApi(page, { locale: 'en' });
	await page.goto('/notes');
	const hostURL = page.url();
	const trigger = page.getByRole('banner').getByRole('button', { name: 'Open the Bookheap', exact: true });
	await trigger.click();
	const dialog = page.getByRole('dialog', { name: 'Bookheap', exact: true });
	await expect(dialog).toBeVisible();
	await expect(dialog.getByRole('heading', { name: 'Bookheap', level: 2, exact: true })).toBeVisible();
	expect(page.url()).toBe(hostURL);
	await expect(page.getByRole('main').getByRole('heading', { name: 'Annotations', level: 1, exact: true })).toBeAttached();
	await page.getByTestId('bh4-dialog-close').click();
	await expect(dialog).toHaveCount(0);
	expect(page.url()).toBe(hostURL);
	await expect(trigger).toBeFocused();
	expect(unexpected).toEqual([]);
});

for (const locale of ['en', 'zh'] as const) {
	test(`retired ${locale} bookmarks links redirect to the book list`, async ({ page }) => {
		const unexpected = await mockApi(page, { locale });
		await page.goto(locale === 'zh' ? '/zh/bookmarks' : '/bookmarks');
		await expect(page).toHaveURL(/\/(?:zh\/)?books$/);
		await expect(page.getByRole('main').getByRole('heading', {
			name: locale === 'zh' ? '全部图书' : 'All Books', level: 1, exact: true
		})).toHaveClass('sr-only');
		expect(unexpected).toEqual([]);
	});
}

test('account settings opens a tabbed dialog without replacing the current page', async ({ page }) => {
	const unexpected = await mockApi(page, { locale: 'en' });
	await page.goto('/books');
	const main = page.getByRole('main');
	await expect(main.getByRole('heading', { name: 'All Books', level: 1, exact: true })).toBeAttached();
	await page.getByRole('button', { name: 'Account Menu', exact: true }).click();
	await page.getByRole('menuitem', { name: 'Settings', exact: true }).click();
	const dialog = page.getByRole('dialog', { name: 'Settings', exact: true });
	await expect(dialog).toBeVisible();
	await expect(page).toHaveURL('/settings/profile');
	await expect(dialog.getByRole('tab', { name: 'Profile', exact: true })).toHaveAttribute('aria-selected', 'true');
	await expect(main.getByRole('heading', { name: 'All Books', level: 1, exact: true })).toBeAttached();
	await dialog.getByRole('tab', { name: 'Datetime', exact: true }).click();
	await expect(page).toHaveURL('/settings/datetime');
	await expect(dialog.getByRole('combobox', { name: 'Timezone', exact: true })).toBeVisible();
	await expect(dialog.getByRole('combobox', { name: 'Language', exact: true })).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(dialog).toHaveCount(0);
	await expect(page).toHaveURL('/books');
	expect(unexpected).toEqual([]);
});
