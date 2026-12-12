import { expect, test, type Page } from '@playwright/test';

test.use({ launchOptions: { ignoreDefaultArgs: ['--hide-scrollbars'] } });

async function authenticate(page: Page, role = 'user', locale = 'en') {
	await page.route('**/api/v1/me/book-states**', (route) => route.fulfill({ json: { items: [] } }));
	await page.route('**/api/v1/sync/pull?*', (route) => route.fulfill({ json: {
		cursor: 0, user_books: [], reading_progress: [], highlights: [], user_settings: []
	} }));
	await page.route('**/api/v1/setup', (route) => route.fulfill({ json: { required: false } }));
	await page.route('**/api/v1/auth/me', (route) =>
		route.fulfill({ json: { user: { id: 1, username: 'reader', display_name: 'Reader', role, locale } } })
	);
	await page.route('**/api/v1/me/capabilities', (route) =>
		route.fulfill({ json: {
			can_upload_public: role === 'admin', personal_library_id: null, private_shelf_unlocked: false
		} })
	);
	await page.route('**/api/v1/me/profile**', (route) =>
		route.fulfill({ json: { user: { id: 1, username: 'reader', display_name: 'Reader', email: '', role, locale } } })
	);
	await page.route('**/api/v1/me/settings*', (route) => route.fulfill({ json: { settings: [] } }));
	await page.route('**/api/v1/shelves**', (route) => route.fulfill({ json: {
		items: [{
			id: 7, kind: 'private', owner_id: 1, name: 'Weekend reads', description: null, created_by: 1,
			visible_book_count: 3, created_at: '2026-11-03T00:00:00Z', updated_at: '2026-11-03T00:00:00Z'
		}],
		next_cursor: null
	} }));
	for (const [key, id] of [['unshelved', 8], ['favorites', 9]] as const) {
		await page.route(`**/api/v1/shelves/system/${key}`, (route) => route.fulfill({ json: { shelf: {
			id, kind: 'private', mode: 'system', system_key: key, owner_id: 1, name: key,
			description: null, created_by: 1, visible_book_count: 0,
			created_at: '2026-11-03T00:00:00Z', updated_at: '2026-11-03T00:00:00Z'
		} } }));
	}
	await page.route('**/api/v1/libraries**', (route) => route.fulfill({ json: {
		items: [{ id: 1, name: 'Fiction', slug: 'fiction', created_at: '2026-11-03T00:00:00Z', updated_at: '2026-11-03T00:00:00Z' }],
		next_cursor: null
	} }));
	await page.route('**/api/v1/me/notes?*', (route) => route.fulfill({ json: { items: [], next_cursor: null, total: 0 } }));
	await page.route('**/api/v1/stats/books?*', (route) => route.fulfill({ json: {
		timezone: 'UTC', total_books: 0, added_over_time: [], publication_years: [], genres: [],
		languages: [], formats: [], page_counts: [], top_authors: [], largest_books: [], most_pages: []
	} }));
	await page.route('**/api/v1/stats/reading/heatmap?*', (route) => {
		const params = new URL(route.request().url()).searchParams;
		return route.fulfill({ json: {
			year: Number(params.get('year')),
			timezone: params.get('timezone'), daily: [], books: { read: 0, read_and_reading: 0 }
		} });
	});
	await page.route('**/api/v1/stats/reading/section?*', (route) => {
		const params = new URL(route.request().url()).searchParams;
		return route.fulfill({ json: {
			year: Number(params.get('year')), month: Number(params.get('month') ?? 0),
			from: '2026-11-01', to: '2026-11-30', timezone: params.get('timezone'),
			summary: { active_seconds: 0, session_count: 0, books: 0, active_days: 0, avg_active_day_seconds: 0,
				previous: { active_seconds: 0, session_count: 0, books: 0, active_days: 0 } },
			books: [], daily: [], weekdays: Array(7).fill(0), hours: Array(24).fill(0)
		} });
	});
}

const book = {
	id: 21, library_id: 1, title: 'A Book', sort_title: 'A Book', subtitle: null, description: null,
	language: null, publisher: null, published_date: null, page_count: null, cover_url: null, cover_source: null,
	authors: [{ id: 4, name: 'A Writer', role: 'author', position: 0 }], series: null, tags: [],
	identifiers: [], files: [], field_sources: [],
	created_at: '2026-11-03T00:00:00Z', updated_at: '2026-11-03T00:00:00Z'
};

async function mockCatalog(page: Page) {
	const bookQueries: URLSearchParams[] = [];
	await page.route('**/api/v1/books?*', (route) => {
		bookQueries.push(new URL(route.request().url()).searchParams);
		return route.fulfill({ json: { items: [book], next_cursor: null } });
	});
	await page.route('**/api/v1/books/21', (route) => route.fulfill({ json: { book } }));
	for (const kind of ['authors', 'series', 'tags']) {
		await page.route(`**/api/v1/${kind}?*`, (route) => route.fulfill({ json: {
			items: kind === 'authors' ? [{ id: 4, name: 'A Writer', visible_book_count: 1 }] : [], next_cursor: null
		} }));
	}
	return bookQueries;
}

async function expectNoHorizontalOverflow(page: Page) {
	const widths = await page.evaluate(() => ({
		viewport: document.documentElement.clientWidth,
		content: document.documentElement.scrollWidth
	}));
	expect(widths.content).toBeLessThanOrEqual(widths.viewport);
}

async function mockSystemLibraries(page: Page) {
	const timestamp = '2026-11-03T00:00:00Z';
	await page.route('**/api/v1/libraries?*', (route) => route.fulfill({ json: { items: [
		{ id: 1, name: 'Public Library', slug: 'public', icon: '', personal: false, visible_book_count: 7,
			created_at: timestamp, updated_at: timestamp },
		{ id: 2, name: 'Private Library', slug: 'private', icon: '', personal: true, visible_book_count: 2,
			created_at: timestamp, updated_at: timestamp }
	], next_cursor: null } }));
}

function contrastRatio(foreground: string, background: string): number {
	const luminance = (color: string) => {
		const channels = color.match(/\d+(?:\.\d+)?/g)?.slice(0, 3).map(Number);
		if (!channels || channels.length !== 3) throw new Error(`Unexpected computed color: ${color}`);
		const [red, green, blue] = channels.map((channel) => {
			const value = channel / 255;
			return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
		});
		return 0.2126 * red + 0.7152 * green + 0.0722 * blue;
	};
	const values = [luminance(foreground), luminance(background)].sort((a, b) => b - a);
	return (values[0] + 0.05) / (values[1] + 0.05);
}

test('Favorites opens from the header on desktop and mobile, never from the sidebar', async ({ page }) => {
	await authenticate(page);
	await mockCatalog(page);
	await page.route('**/api/v1/shelves/system/favorites/books?*', (route) =>
		route.fulfill({ json: { items: [book], next_cursor: null } })
	);
	for (const width of [1280, 390]) {
		await page.setViewportSize({ width, height: 900 });
		await page.goto('/books');
		const sidebar = page.getByRole('navigation', { name: 'Main navigation' });
		if (width < 1024) {
			await page.getByRole('button', { name: 'Open navigation menu' }).click();
			await expect(sidebar.getByRole('link', { name: /^Favorites/ })).toHaveCount(0);
			await page.getByRole('button', { name: 'Close navigation menu' }).click();
		} else {
			await expect(sidebar.getByRole('link', { name: /^Favorites/ })).toHaveCount(0);
		}
		const trigger = page.getByTestId('favorites-nav-button');
		await expect(trigger).toBeVisible();
		await trigger.click();
		const dialog = page.getByRole('dialog', { name: 'Favorites' });
		await expect(dialog).toBeVisible();
		await expect(dialog.getByTestId('favorites-dialog-link')).toContainText('A Book');
		await dialog.getByRole('button', { name: 'Close' }).click();
		await expect(dialog).toBeHidden();
		await expect(trigger).toBeFocused();
	}
});

test('sidebar is a flat five-row menu without titles or dividers', async ({ page }) => {
	await authenticate(page);
	await mockCatalog(page);
	await mockSystemLibraries(page);
	await page.setViewportSize({ width: 1280, height: 800 });
	await page.goto('/books');

	const sidebar = page.getByRole('navigation', { name: 'Main navigation' });
	await expect(sidebar.getByRole('heading')).toHaveCount(0);
	const rows = sidebar.locator('a.shell-link');
	await expect(rows).toHaveCount(5);
	await expect(rows.nth(0)).toHaveText('Dashboard');
	await expect(rows.nth(1)).toContainText('Public Library');
	await expect(rows.nth(2)).toContainText('Private Library');
	await expect(rows.nth(3)).toHaveText('Collections');
	await expect(rows.nth(4)).toHaveText('Others');
	await expect(rows.nth(1).locator('svg')).toHaveAttribute('data-icon', 'globe');
	await expect(rows.nth(2).locator('svg')).toHaveAttribute('data-icon', 'lock');
	await expect(rows.nth(3).locator('svg')).toHaveAttribute('data-icon', 'list-tree');

	// Collections is a destination, not a disclosure: no chevron, no child rows.
	await expect(rows.nth(3)).toHaveAttribute('href', '/shelves');
	await expect(sidebar.getByRole('button', { name: 'Collections' })).toHaveCount(0);
	await expect(sidebar.locator('#sidebar-collection-list')).toHaveCount(0);
	await expect(sidebar.getByRole('link', { name: /^Weekend reads/ })).toHaveCount(0);
	await expect(sidebar.getByRole('button', { name: 'New Collection' })).toHaveCount(0);
	// The nav body only holds rows: the presentation dividers are gone.
	await expect(sidebar.locator('.shell-scroll > div[role="presentation"]')).toHaveCount(0);
});

test('header and sidebar float as matching panels, content cards sit on an invisible area and scroll under an opaque header band', async ({ page }) => {
	await authenticate(page);
	await mockCatalog(page);
	await page.emulateMedia({ colorScheme: 'light' });
	await page.goto('/books');
	await expect(page.getByRole('navigation', { name: 'Main navigation' })).toBeVisible();

	for (const theme of ['light', 'dark']) {
		if (theme === 'dark') await page.getByRole('button', { name: 'Switch to Dark Mode' }).click();
		for (const width of [1024, 1280, 1600]) {
			await page.setViewportSize({ width, height: 900 });
			const metrics = await page.evaluate(() => {
				const measure = (selector: string) => {
					const element = document.querySelector(selector);
					if (!(element instanceof HTMLElement)) throw new Error(`Missing panel: ${selector}`);
					const box = element.getBoundingClientRect();
					const style = getComputedStyle(element);
					return {
						left: box.left, right: box.right, top: box.top, bottom: box.bottom,
						radius: style.borderTopLeftRadius,
						borders: [style.borderTopWidth, style.borderRightWidth, style.borderBottomWidth, style.borderLeftWidth],
						shadow: style.boxShadow,
						background: style.backgroundColor
					};
				};
				const body = document.querySelector('.shell-body');
				if (!(body instanceof HTMLElement)) throw new Error('The shell body is missing');
				return {
					gap: parseFloat(getComputedStyle(body).gap),
					layoutRight: document.documentElement.getBoundingClientRect().right,
					pageBackground: getComputedStyle(document.querySelector('.app-shell')!).backgroundColor,
					band: measure('.shell-header-band'),
					header: measure('.shell-header'),
					sidebar: measure('#app-sidebar'),
					panel: measure('#main-content > div')
				};
			});
			expect(metrics.header.left).toBe(metrics.gap);
			expect(metrics.header.top).toBe(metrics.gap);
			expect(metrics.header.right).toBe(metrics.layoutRight - metrics.gap);
			expect(metrics.sidebar.left).toBe(metrics.header.left);
			expect(metrics.sidebar.top - metrics.header.bottom).toBe(metrics.gap);
			expect(metrics.band.bottom).toBe(metrics.sidebar.top);
			expect(metrics.band.background).toBe(metrics.pageBackground);
			expect(metrics.panel.top).toBe(metrics.sidebar.top);
			expect(metrics.panel.left - metrics.sidebar.right).toBe(metrics.gap);
			expect(metrics.panel.right).toBe(metrics.header.right);
			expect(metrics.sidebar.bottom).toBe(900 - metrics.gap);
			expect(metrics.panel.background).toBe('rgba(0, 0, 0, 0)');
			expect(metrics.panel.borders).toEqual(['0px', '0px', '0px', '0px']);
			expect(metrics.panel.shadow).toBe('none');
			expect(metrics.sidebar.radius).toBe(metrics.header.radius);
			for (const panel of [metrics.header, metrics.sidebar]) {
				expect(panel.borders).toEqual(['1px', '1px', '1px', '1px']);
				expect(panel.shadow).not.toBe('none');
			}
			await expectNoHorizontalOverflow(page);
		}
	}

	await page.locator('#main-content > div').evaluate((panel) => {
		const spacer = document.createElement('div');
		spacer.style.height = '2000px';
		panel.append(spacer);
	});
	await page.evaluate(() => window.scrollTo(0, 600));
	await expect(page.locator('.shell-header-band')).toHaveCSS('top', '0px');
	const [band, header, sidebar] = await Promise.all([
		page.locator('.shell-header-band').boundingBox(),
		page.getByRole('banner').boundingBox(),
		page.locator('#app-sidebar').boundingBox()
	]);
	if (!band || !header || !sidebar) throw new Error('A sticky panel is missing');
	expect(band.y).toBe(0);
	expect(band.y + band.height).toBe(sidebar.y);
	expect(header.y).toBe(20);
	expect(sidebar.y).toBe(header.y + header.height + 20);
	expect(sidebar.y + sidebar.height).toBe(880);

	await page.goto('/books/21');
	const tabs = page.getByRole('navigation', { name: 'Book sections' });
	await expect(tabs).toBeVisible();
	await tabs.evaluate((nav) => {
		const content = nav.parentElement?.parentElement;
		if (!content) throw new Error('The book tabs container is missing');
		const spacer = document.createElement('div');
		spacer.style.height = '2000px';
		content.append(spacer);
	});
	await page.evaluate(() => window.scrollTo(0, 600));
	await expect(tabs.locator('..')).toHaveCSS('top', '96px');
	const tabsBox = await tabs.locator('..').boundingBox();
	if (!tabsBox) throw new Error('The sticky book tabs are missing');
	expect(tabsBox.y).toBe(96);
	expect(tabsBox.y).toBe(band.y + band.height);
});

test('sidebar navigation keeps shell geometry stable between scrolling and non-scrolling pages', async ({ page }) => {
	await authenticate(page);
	await mockCatalog(page);
	await page.route('**/api/v1/authors?*', (route) => route.fulfill({ json: {
		items: Array.from({ length: 40 }, (_, index) => ({
			id: index + 1, name: `Writer ${index + 1}`, visible_book_count: 1
		})),
		next_cursor: null
	} }));

	const geometry = () => page.evaluate(() => {
		const measure = (selector: string) => {
			const element = document.querySelector(selector);
			if (!(element instanceof HTMLElement)) throw new Error(`Missing shell element: ${selector}`);
			const { x, y, width, height } = element.getBoundingClientRect();
			return { x, y, width, height };
		};
		const { x, y, width } = measure('#main-content');
		return {
			header: measure('.shell-header'),
			sidebar: measure('#app-sidebar'),
			content: { x, y, width }
		};
	});
	const scrolls = () => page.evaluate(() =>
		document.documentElement.scrollHeight > document.documentElement.clientHeight
	);

	for (const width of [1024, 1280, 1600]) {
		await page.setViewportSize({ width, height: 900 });
		await page.goto('/books');
		await expect(page.getByTitle('A Book', { exact: true })).toBeVisible();
		await expect.poll(scrolls).toBe(false);
		const shortPage = await geometry();

		const navigation = page.getByRole('navigation', { name: 'Main navigation' });
		await page.goto('/authors');
		await expect(page.getByRole('main').getByRole('link', { name: 'Writer 40', exact: true })).toBeAttached();
		await expect.poll(scrolls).toBe(true);
		expect(await geometry()).toEqual(shortPage);
		await expectNoHorizontalOverflow(page);

		await page.goto('/books');
		await expect(page.getByTitle('A Book', { exact: true })).toBeVisible();
		await expect.poll(scrolls).toBe(false);
		expect(await geometry()).toEqual(shortPage);
	}
});

test('desktop sidebar lists Dashboard, Others, the two system libraries, and Collections', async ({ page }) => {
	await authenticate(page);
	const bookQueries = await mockCatalog(page);
	await mockSystemLibraries(page);
	await page.setViewportSize({ width: 1280, height: 800 });

	await page.goto('/books?author_id=4&sort=added');
	const sidebar = page.getByRole('navigation', { name: 'Main navigation' });
	await expect(sidebar).toBeVisible();
	await expect(page.getByRole('button', { name: 'Open navigation menu' })).toBeHidden();
	await expect(sidebar.getByRole('link', { name: 'Dashboard', exact: true })).toBeVisible();
	await expect(sidebar.getByRole('link', { name: 'Others', exact: true })).toBeVisible();
	await expect(sidebar.getByRole('link', { name: /^Annotations/ })).toHaveCount(0);
	await expect(sidebar.getByRole('link', { name: 'History', exact: true })).toHaveCount(0);
	await expect(sidebar.locator('a[href="/shelves/system/favorites"]')).toHaveCount(0);
	await expect(sidebar.locator('a[href="/bookmarks"]')).toHaveCount(0);
	await expect(sidebar.getByRole('link', { name: 'Dashboard' })).not.toHaveAttribute('aria-current', 'page');
	await expect(sidebar.getByRole('link', { name: 'Admin', exact: true })).toHaveCount(0);
	await expect(sidebar.getByRole('link', { name: 'Search', exact: true })).toHaveCount(0);

	const libraries = sidebar.locator('[data-slot="sidebar-libraries"]');
	const collections = sidebar.locator('[data-slot="sidebar-collections"]');
	// The catalog block keeps the two system libraries plus one Collections destination.
	await expect(collections.getByRole('link', { name: 'Collections', exact: true })).toHaveAttribute('href', '/shelves');
	await expect(collections.getByRole('link', { name: /^Public Library/ })).toHaveCount(0);
	await expect(libraries.getByRole('link')).toHaveCount(2);
	await expect(libraries.getByRole('link', { name: /^Public Library/ })).toBeVisible();
	await expect(libraries.getByRole('link', { name: /^Private Library/ })).toBeVisible();
	// Neither block keeps a title, a child collection, or an actions menu.
	await expect(sidebar.getByRole('heading')).toHaveCount(0);
	await expect(libraries.getByRole('button')).toHaveCount(0);
	await expect(sidebar.getByRole('button', { name: /Actions/ })).toHaveCount(0);
	await expect(sidebar.getByRole('link', { name: /Favorites/ })).toHaveCount(0);
	await expect(sidebar.getByRole('link', { name: /Weekend reads/ })).toHaveCount(0);
	await expect(page.locator('[data-slot="sidebar-footer"]')).toBeVisible();

	await expect(page.getByRole('heading', { name: 'All Books', level: 1 })).toHaveClass('sr-only');
	await expect(page.getByTitle('A Book', { exact: true })).toBeVisible();
	await expect(page.getByLabel('Author')).toHaveValue('4');
	expect(bookQueries[0].has('library_id')).toBe(false);
	expect(bookQueries[0].get('author_id')).toBe('4');
	expect(bookQueries[0].get('sort')).toBe('added');
	await expect(page.getByRole('link', { name: 'Settings' })).toHaveCount(0);
	const account = page.getByRole('button', { name: 'Account Menu' });
	await expect(account).toBeVisible();
	await account.click();
	await expect(page.getByRole('menuitem', { name: 'Settings' })).toBeVisible();
	await expect(page.getByRole('menuitem', { name: 'Sign out' })).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(account).toBeFocused();
	await expectNoHorizontalOverflow(page);

	const box = await page.locator('#app-sidebar').boundingBox();
	expect(box?.width).toBeGreaterThanOrEqual(240);
	expect(box?.width).toBeLessThanOrEqual(260);
	const main = await page.locator('#main-content').boundingBox();
	expect(main?.width).toBeGreaterThan(900);

	await page.getByTitle('A Book', { exact: true }).click({ position: { x: 10, y: 40 } });
	await expect(page).toHaveURL('/books/21');
	await libraries.getByRole('link', { name: /^Public Library/ }).click();
	await expect(page).toHaveURL('/library/1');
	await expect(libraries.getByRole('link', { name: /^Public Library/ })).toHaveAttribute('aria-current', 'page');

	await sidebar.getByRole('link', { name: 'Dashboard' }).click();
	await expect(page).toHaveURL('/');
	await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toHaveClass('sr-only');
});

test('administrators see the Admin entry with localized Chinese navigation', async ({ page }) => {
	await authenticate(page, 'admin', 'zh');
	await page.goto('/');
	const sidebar = page.getByRole('navigation', { name: '主导航' });
	await expect(sidebar.getByRole('region', { name: '主页' }).getByRole('link')).toHaveText([/仪表盘/, /收藏/, /批注/]);
	await expect(sidebar.locator('a[href="/bookmarks"]')).toHaveCount(0);
	await expect(page.getByRole('banner').getByRole('button', { name: '消息', exact: true })).toBeVisible();
	await expect(sidebar.getByRole('link', { name: '管理面板', exact: true })).toHaveAttribute('href', '/admin');
	await expect(sidebar.getByRole('link', { name: '仪表盘' })).toHaveAttribute('aria-current', 'page');
});

test('keeps the mobile search and messages controls separate and usable', async ({ page }) => {
	await authenticate(page, 'admin');
	await mockCatalog(page);
	await page.setViewportSize({ width: 360, height: 844 });
	await page.goto('/books');
	const header = page.getByRole('banner');
	const search = header.getByRole('searchbox', { name: 'Search Books' });
	const messages = header.getByRole('button', { name: 'Messages', exact: true });
	for (const width of [320, 360, 768]) {
		await page.setViewportSize({ width, height: 844 });
		const [inputBox, messagesBox] = await Promise.all([search.boundingBox(), messages.boundingBox()]);
		if (!inputBox || !messagesBox) throw new Error('A header control is not visible');
		expect(inputBox.width).toBeGreaterThanOrEqual(64);
		expect(inputBox.x + inputBox.width).toBeLessThanOrEqual(messagesBox.x);
		await expectNoHorizontalOverflow(page);
	}
	await search.fill('panda');
	await search.press('Enter');
	await expect(page).toHaveURL('/search?q=panda');
});

test('mobile drawer toggles by keyboard, traps focus, closes on Escape and navigation', async ({ page }) => {
	await authenticate(page);
	await mockCatalog(page);
	await page.setViewportSize({ width: 390, height: 844 });
	await page.goto('/');
	await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toHaveClass('sr-only');

	const toggle = page.getByRole('button', { name: 'Open navigation menu' });
	await expect(toggle).toHaveAttribute('aria-expanded', 'false');
	await expect(page.getByRole('navigation', { name: 'Main navigation' })).toBeHidden();
	await expectNoHorizontalOverflow(page);

	await toggle.focus();
	await page.keyboard.press('Enter');
	const close = page.getByRole('button', { name: 'Close navigation menu' });
	await expect(close).toHaveAttribute('aria-expanded', 'true');
	const drawer = page.getByRole('dialog', { name: 'Sidebar' });
	await expect(drawer).toBeVisible();
	await expect(drawer.locator('a[href="/bookmarks"]')).toHaveCount(0);
	const [headerBox, drawerBox] = await Promise.all([
		page.getByRole('banner').boundingBox(), drawer.boundingBox()
	]);
	if (!headerBox || !drawerBox) throw new Error('A mobile shell panel is missing');
	expect(headerBox.x).toBe(8);
	expect(drawerBox.x).toBe(headerBox.x);
	expect(drawerBox.y).toBe(headerBox.y + headerBox.height + 8);
	expect(drawerBox.y + drawerBox.height).toBe(836);
	await expect(drawer).toHaveCSS('border-radius', '16px');
	await expect(drawer.getByRole('link', { name: 'Dashboard' })).toBeFocused();
	await expect(drawer.getByRole('button', { name: 'Language' })).toBeVisible();
	await expect(drawer.getByRole('button', { name: 'Switch to Dark Mode' })).toBeVisible();
	const drawerLanguage = drawer.getByRole('button', { name: 'Language' });
	await drawerLanguage.click();
	const languageDialog = page.getByRole('dialog', { name: 'Language' });
	await expect(languageDialog.getByRole('option', { name: 'English', exact: true })).toBeFocused();
	await page.keyboard.press('Escape');
	await expect(drawerLanguage).toBeFocused();
	await expect(drawer).toBeVisible();
	await drawer.getByRole('link', { name: 'Dashboard' }).focus();

	await page.keyboard.press('Shift+Tab');
	await expect(close).toBeFocused();
	await page.keyboard.press('Shift+Tab');
	await expect(drawer.locator(':focus')).toHaveCount(1);
	await expectNoHorizontalOverflow(page);

	await page.keyboard.press('Escape');
	await expect(drawer).toBeHidden();
	await expect(toggle).toBeFocused();
	await expect(toggle).toHaveAttribute('aria-expanded', 'false');

	await toggle.click();
	await page.getByRole('dialog', { name: 'Sidebar' }).getByRole('link', { name: 'Dashboard' }).click();
	await expect(page).toHaveURL('/');
	await expect(page.getByRole('dialog', { name: 'Sidebar' })).toBeHidden();
	await expectNoHorizontalOverflow(page);
});

test('public pages keep language and theme controls without the sidebar', async ({ page }) => {
	await page.route('**/api/v1/setup', (route) => route.fulfill({ json: { required: false } }));
	await page.route('**/api/v1/auth/me', (route) => route.fulfill({
		status: 401, contentType: 'application/problem+json', body: JSON.stringify({ title: 'Unauthorized', status: 401 })
	}));
	await page.goto('/books');
	await expect(page).toHaveURL('/login');
	await expect(page.getByRole('heading', { name: 'Sign In' })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Language' })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Switch to Dark Mode' })).toBeVisible();
	await expect(page.locator('#app-sidebar')).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Open navigation menu' })).toHaveCount(0);
});

test('header controls keep their order and responsive visibility', async ({ page }) => {
	await authenticate(page, 'admin');
	await page.setViewportSize({ width: 1440, height: 900 });
	await page.goto('/books');
	const header = page.getByRole('banner');
	const orderedControls = [
		header.getByRole('searchbox', { name: 'Search Books' }),
		header.getByRole('button', { name: 'Upload' }),
		header.getByRole('button', { name: 'Language' }),
		header.getByRole('button', { name: 'Switch to Dark Mode' }),
		header.getByRole('button', { name: 'Account Menu' })
	];
	await Promise.all(orderedControls.map((control) => expect(control).toBeVisible()));
	const positions = await Promise.all(orderedControls.map(async (control) => (await control.boundingBox())?.x));
	expect(positions.every((position) => position !== undefined)).toBe(true);
	expect(positions).toEqual(positions.toSorted((a, b) => a! - b!));

	for (const width of [768, 360, 320]) {
		await page.setViewportSize({ width, height: 844 });
		await expect(header.getByRole('button', { name: 'Account Menu' })).toBeVisible();
		await expect(header.getByRole('button', { name: 'Upload' })).toBeVisible();
		if (width < 640) {
			await expect(header.getByRole('button', { name: 'Language' })).toBeHidden();
			await expect(header.getByRole('button', { name: 'Switch to Dark Mode' })).toBeHidden();
		} else {
			await expect(header.getByRole('button', { name: 'Language' })).toBeVisible();
			await expect(header.getByRole('button', { name: 'Switch to Dark Mode' })).toBeVisible();
		}
		await expectNoHorizontalOverflow(page);
	}
});

test('language selection persists through the profile API and shows local-only fallback', async ({ page }) => {
	let selectedLocale = 'en';
	await authenticate(page);
	await page.route('**/api/v1/auth/me', (route) =>
		route.fulfill({ json: { user: { id: 1, username: 'reader', display_name: 'Reader', role: 'user', locale: selectedLocale } } })
	);
	let profileBody: unknown;
	await page.route('**/api/v1/me/profile', async (route) => {
		profileBody = route.request().postDataJSON();
		selectedLocale = (profileBody as { locale: string }).locale;
		await route.fulfill({ json: { user: { id: 1, username: 'reader', display_name: 'Reader', role: 'user', locale: selectedLocale } } });
	});
	await page.goto('/');
	await expect(page.getByRole('button', { name: 'Account Menu' })).toBeVisible();
	await page.getByRole('button', { name: 'Language' }).click();
	await expect(page.getByRole('dialog', { name: 'Language' })).toBeVisible();
	const chinese = page.getByRole('option', { name: /简体中文/ });
	await expect(chinese).not.toBeFocused();
	await chinese.click();
	await expect.poll(() => profileBody).toEqual({ locale: 'zh' });
	await expect(page.locator('html')).toHaveAttribute('lang', 'zh');

	await page.route('**/api/v1/me/profile', (route) =>
		route.fulfill({ status: 503, contentType: 'application/problem+json', body: JSON.stringify({ title: 'Unavailable', status: 503 }) })
	);
	await page.getByRole('button', { name: '语言' }).click();
	await page.getByRole('option', { name: /English/ }).click();
	const localOnlyNotice = page.getByText('Language changed on this device only', { exact: true });
	await expect(localOnlyNotice).toHaveAttribute('role', 'status');
	await expect(page.locator('html')).toHaveAttribute('lang', 'en');
	await page.reload();
	await expect(page.locator('html')).toHaveAttribute('lang', 'en');
	await expect(page.getByText('Language changed on this device only', { exact: true })).toHaveCount(0);
});

test('follows the system language until an explicit language is chosen', async ({ page }) => {
	await page.addInitScript(() => {
		Object.defineProperty(navigator, 'languages', { configurable: true, get: () => ['en-US'] });
		localStorage.setItem('pandalibrary.language-mode', 'system');
	});
	await authenticate(page, 'user', 'zh');
	await page.goto('/');
	await expect(page.locator('html')).toHaveAttribute('lang', 'en');

	await page.getByRole('button', { name: 'Language' }).click();
	await expect(page.getByRole('option', { name: /English/ })).toContainText('System');
	await page.keyboard.press('Escape');

	await page.addInitScript(() => {
		Object.defineProperty(navigator, 'languages', { configurable: true, get: () => ['zh-CN'] });
	});
	await page.reload();
	await expect(page.locator('html')).toHaveAttribute('lang', 'zh');
});

test('signed-out language selection updates the login page', async ({ page }) => {
	await page.route('**/api/v1/setup', (route) => route.fulfill({ json: { required: false } }));
	await page.route('**/api/v1/auth/me', (route) => route.fulfill({
		status: 401, contentType: 'application/problem+json', body: JSON.stringify({ title: 'Unauthorized', status: 401 })
	}));
	await page.goto('/login');
	await page.getByRole('button', { name: 'Language' }).click();
	await page.getByRole('option', { name: /简体中文/ }).click();
	await expect(page.locator('html')).toHaveAttribute('lang', 'zh');
	await expect(page.getByRole('heading', { name: '登录' })).toBeVisible();
});

test('theme choice persists and avatar menu supports keyboard navigation', async ({ page }) => {
	await authenticate(page);
	await page.emulateMedia({ colorScheme: 'light' });
	await page.goto('/');
	await expect(page.getByRole('button', { name: 'Account Menu' })).toBeVisible();
	const theme = page.getByRole('button', { name: 'Switch to Dark Mode' });
	const panel = page.locator('.app-panel');
	const surfaces = () => panel.evaluate((element) => {
		const card = document.createElement('div');
		card.className = 'card';
		element.append(card);
		const shell = document.querySelector('.app-shell');
		if (!shell) throw new Error('The app shell is missing');
		const colors = { page: getComputedStyle(shell).backgroundColor, card: getComputedStyle(card).backgroundColor };
		const muted = ['text-slate-400', 'text-slate-500'].map((className) => {
			const sample = document.createElement('span');
			sample.className = className;
			card.append(sample);
			const color = getComputedStyle(sample).color;
			sample.remove();
			return color;
		});
		card.remove();
		return { ...colors, muted };
	});
	const light = await surfaces();
	expect(light.card).not.toBe(light.page);
	expect(contrastRatio(light.muted[1], light.page)).toBeGreaterThanOrEqual(4.5);
	await theme.focus();
	await page.keyboard.press('Space');
	await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
	await expect(page.locator('html')).toHaveCSS('color-scheme', 'dark');
	const dark = await surfaces();
	expect(dark.page).not.toBe(light.page);
	// Cards must read as raised: lighter than the page in dark mode, not darker.
	expect(contrastRatio('rgb(0, 0, 0)', dark.card)).toBeGreaterThan(contrastRatio('rgb(0, 0, 0)', dark.page));
	for (const color of dark.muted) {
		expect(contrastRatio(color, dark.card)).toBeGreaterThanOrEqual(4.5);
		expect(contrastRatio(color, dark.page)).toBeGreaterThanOrEqual(4.5);
	}
	await page.reload();
	await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');

	const account = page.getByRole('button', { name: 'Account Menu' });
	await account.focus();
	await page.keyboard.press('Enter');
	const settings = page.getByRole('menuitem', { name: 'Settings' });
	const signOut = page.getByRole('menuitem', { name: 'Sign out' });
	await expect(settings).toBeFocused();
	await page.keyboard.press('ArrowDown');
	await expect(signOut).toBeFocused();
	await page.keyboard.press('Home');
	await expect(settings).toBeFocused();
	await page.keyboard.press('End');
	await expect(signOut).toBeFocused();
	await page.keyboard.press('Escape');
	await expect(account).toBeFocused();
});

test('device book display overrides control the shared book grid size and spacing', async ({ page }) => {
	await authenticate(page);
	await mockCatalog(page);
	await page.route('**/api/v1/libraries/1', (route) => route.fulfill({ json: {
		library: { id: 1, name: 'Fiction', slug: 'fiction', visible_book_count: 1,
			created_at: '2026-11-03T00:00:00Z', updated_at: '2026-11-03T00:00:00Z' }
	} }));
	const timestamp = '2026-11-03T00:00:00Z';
	await page.route('**/api/v1/wordbooks', (route) => route.fulfill({ json: { wordbooks: [{
		id: 1, name: 'My words', description: '', cover_color: '', cover_image: '', entry_count: 0,
		book_count: 0, is_default: true, archived: false, created_at: timestamp, updated_at: timestamp
	}] } }));
	await page.route('**/api/v1/wordbooks/1/entries', (route) => route.fulfill({ json: { entries: [] } }));
	await page.addInitScript(() => {
		localStorage.setItem('pandalibrary.book-display', JSON.stringify({ size: 160, spacing: 12 }));
	});

	for (const path of ['/libraries', '/shelves', '/others/wordbooks']) {
		await page.goto(path);
		const grid = path === '/others/wordbooks' ? page.locator('[data-wordbooks]') : page.locator('.book-grid-configurable');
		await expect(grid).toHaveAttribute('style', /--book-cover-size:\s*160px/);
		await expect(grid).toHaveAttribute('style', /--book-cover-spacing:\s*12px/);
	}

	await page.goto('/library/1');
	const main = page.getByRole('main');
	const grid = main.locator('.book-grid-configurable');
	const control = main.getByRole('button', { name: 'Cover Size', exact: true });
	await expect(control).toHaveCount(1);
	await expect(grid).toHaveAttribute('style', /--book-cover-size:\s*160px/);

	await control.click();
	await main.getByRole('option', { name: /^Big/ }).click();
	await expect(grid).toHaveAttribute('style', /--book-cover-size:\s*208px/);
	await expect(grid).toHaveAttribute('style', /--book-cover-spacing:\s*20px/);
	await expect.poll(() => page.evaluate(() => {
		const saved = JSON.parse(localStorage.getItem('pandalibrary.book-display') ?? '{}');
		return Object.values(saved.overrides ?? {});
	})).toEqual([{ size: 208, spacing: 20 }]);

	await control.click();
	await main.getByRole('option', { name: /^Large/ }).click();
	await expect(grid).toHaveAttribute('style', /--book-cover-size:\s*240px/);
	await expect(grid).toHaveAttribute('style', /--book-cover-spacing:\s*24px/);
	await expect.poll(() => page.evaluate(() => {
		const saved = JSON.parse(localStorage.getItem('pandalibrary.book-display') ?? '{}');
		return Object.values(saved.overrides ?? {});
	})).toEqual([{ size: 240, spacing: 24 }]);
});

test('header brand uses the favicon and weight feedback without shifting', async ({ page }) => {
	await page.emulateMedia({ colorScheme: 'light', reducedMotion: 'no-preference' });
	await authenticate(page, 'admin');
	await mockCatalog(page);
	await page.route('**/api/v1/books/count', (route) => route.fulfill({ json: { count: 1 } }));
	await page.route('**/api/v1/messages/unread-count', (route) => route.fulfill({ json: { unread: 0 } }));
	await page.route('**/api/v1/version', (route) => route.fulfill({ json: {
		version: 'test', commit: 'test', commit_date: '2026-11-09T00:00:00Z', dirty: false, release: null
	} }));
	await page.setViewportSize({ width: 1280, height: 800 });
	await page.goto('/books');
	await expect(page.getByRole('button', { name: 'Account Menu' })).toBeVisible();

	const brand = page.getByRole('banner').getByRole('link', { name: 'PandaLibrary', exact: true });
	const logo = brand.locator('img');
	const text = brand.locator('.shell-brand-text');
	const width = () => brand.evaluate((element) => element.getBoundingClientRect().width);
	const expectActive = async (color: string) => {
		await expect(brand).toHaveCSS('text-decoration-line', 'none');
		await expect(text).toHaveCSS('text-decoration-line', 'none');
		await expect(text).toHaveCSS('font-weight', '700');
		await expect(text).toHaveCSS('color', color);
	};

	await brand.hover();
	await expect(brand).toHaveCSS('text-decoration-line', 'none');
	await page.mouse.move(0, 0);
	await expect(brand).toHaveAttribute('href', '/');
	await expect(brand).toHaveCSS('font-size', '14px');
	await expect(logo).toHaveAttribute('src', '/panda-icon.svg');
	await expect(logo).toHaveAttribute('alt', '');
	await expect(logo).toHaveAttribute('width', '28');
	await expect(logo).toHaveAttribute('height', '28');
	await expect.poll(() => logo.evaluate((element) =>
		element instanceof HTMLImageElement ? element.naturalWidth : 0
	)).toBeGreaterThan(0);
	await expect(logo).not.toHaveCSS('box-shadow', 'none');
	await expect(text).toHaveAttribute('data-text', 'PandaLibrary');
	const imageUrl = await logo.evaluate((element) => {
		if (!(element instanceof HTMLImageElement)) throw new Error('The brand logo is not an image');
		return element.src;
	});
	await expect(page.locator('head link[rel="icon"]')).toHaveJSProperty('href', imageUrl);
	await page.evaluate(async () => { await document.fonts.ready; });

	const themes = [
		{ name: 'light', active: 'rgb(4, 120, 87)' },
		{ name: 'dark', active: 'rgb(167, 243, 208)' }
	] as const;
	for (const theme of themes) {
		if (theme.name === 'dark') await page.getByRole('button', { name: 'Switch to Dark Mode' }).click();
		await expect(page.locator('html')).toHaveAttribute('data-theme', theme.name);
		await page.mouse.move(0, 0);
		await expect(text).toHaveCSS('font-weight', '600');
		const originalWidth = await width();
		await brand.hover();
		await expectActive(theme.active);
		await expect(logo).toHaveCSS('transform', 'matrix(1.06, 0, 0, 1.06, 0, 0)');
		expect(await width()).toBe(originalWidth);

		await page.mouse.move(0, 0);
		await expect(text).toHaveCSS('font-weight', '600');
		await expect(logo).toHaveCSS('transform', 'none');
		await page.getByRole('link', { name: 'Skip to main content' }).focus();
		await page.keyboard.press('Tab');
		await expect(brand).toBeFocused();
		await expectActive(theme.active);
		await expect(logo).toHaveCSS('transform', 'matrix(1.06, 0, 0, 1.06, 0, 0)');
		await expect(brand).toHaveCSS('outline-style', 'solid');
		await expect(brand).toHaveCSS('outline-width', '2px');
		await expect(brand).toHaveCSS('outline-color', theme.active);
		await expect(brand).toHaveCSS('outline-offset', '2px');
		expect(await width()).toBe(originalWidth);
	}

	await page.emulateMedia({ reducedMotion: 'reduce' });
	await expect(logo).toHaveCSS('transition-duration', '0s');
	await expect(logo).toHaveCSS('transform', 'none');
	await expectActive(themes[1].active);
	await page.getByRole('searchbox', { name: 'Search Books' }).focus();
	await brand.hover();
	await expect(logo).toHaveCSS('transform', 'none');

	for (const viewportWidth of [320, 360, 1440]) {
		await page.setViewportSize({ width: viewportWidth, height: 844 });
		await expect(brand).toHaveAccessibleName('PandaLibrary');
		if (viewportWidth < 640) await expect(text).toBeHidden();
		else await expect(text).toBeVisible();
		await expect(logo).toBeVisible();
		await expectNoHorizontalOverflow(page);
	}

	await page.route('**/api/v1/auth/me', (route) => route.fulfill({
		status: 401, contentType: 'application/problem+json', body: JSON.stringify({ title: 'Unauthorized', status: 401 })
	}));
	for (const publicPage of [
		{ path: '/login', required: false, heading: 'Sign In' },
		{ path: '/setup', required: true, heading: 'Set Up PandaLibrary' }
	]) {
		await page.route('**/api/v1/setup', (route) => route.fulfill({ json: { required: publicPage.required } }));
		await page.goto(publicPage.path);
		await expect(page.getByRole('heading', { name: publicPage.heading })).toBeVisible();
		for (const theme of themes) {
			if (await page.locator('html').getAttribute('data-theme') !== theme.name) {
				await page.getByRole('button', { name: `Switch to ${theme.name} mode` }).click();
			}
			for (const viewportWidth of [320, 360, 1440]) {
				await page.setViewportSize({ width: viewportWidth, height: 844 });
				await expect(brand).toHaveAccessibleName('PandaLibrary');
				await expect(text).toBeVisible();
				await expectNoHorizontalOverflow(page);
			}
			await page.setViewportSize({ width: 320, height: 844 });
			await page.mouse.move(0, 0);
			const originalWidth = await width();
			await brand.hover();
			await expectActive(theme.active);
			expect(await width()).toBe(originalWidth);
			await page.mouse.move(0, 0);
			await page.getByRole('link', { name: 'Skip to main content' }).focus();
			await page.keyboard.press('Tab');
			await expect(brand).toBeFocused();
			await expectActive(theme.active);
			expect(await width()).toBe(originalWidth);
		}
	}
});
