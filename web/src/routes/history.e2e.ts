import { expect, test, type Page } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import type { HistoryPage, HistoryRow, HistorySummary } from '#lib/stats/history.js';

const year = new Date().getFullYear();

function row(id: number, date = `${year}-11-13`): HistoryRow {
	return {
		date, book_id: id, title: `History book ${id}`, authors: [`Author ${id}`],
		cover_url: null, cycle: id === 1 ? 3 : 1, active_seconds: 120,
		session_count: 2, day_active_seconds: 6120, day_session_count: 102
	};
}

function summary(selectedYear = year, empty = false): HistorySummary {
	return {
		books: empty ? 0 : 60, active_seconds: empty ? 0 : 37200,
		session_count: empty ? 0 : 120, active_days: empty ? 0 : 3,
		months: Array.from({ length: 12 }, (_, index) => ({
			month: `${selectedYear}-${String(index + 1).padStart(2, '0')}`,
			books: !empty && index === 10 ? 52 : !empty && index === 9 ? 8 : 0,
			active_seconds: !empty && index === 10 ? 30000 : !empty && index === 9 ? 7200 : 0,
			session_count: !empty && index === 10 ? 104 : !empty && index === 9 ? 16 : 0
		})),
		records: {
			busiest_day: empty ? null : { date: `${year}-11-13`, active_seconds: 6120, session_count: 102 },
			longest_session_seconds: empty ? 0 : 3600,
			most_read_book: empty ? null : { book_id: 1, title: 'History book 1', session_count: 12 }
		}
	};
}

function allSummary(): HistorySummary {
	return {
		...summary(year),
		months: [],
		years: [
			{ year: year - 2, books: 0, active_seconds: 0, session_count: 0 },
			{ year: year - 1, books: 2, active_seconds: 3600, session_count: 2 },
			{ year, books: 60, active_seconds: 37200, session_count: 120 }
		]
	};
}

async function setup(page: Page) {
	const state = { requests: [] as string[], failNext: false };
	await page.route('**/api/v1/**', async (route) => {
		const url = new URL(route.request().url());
		const path = url.pathname.slice('/api/v1'.length);
		if (path === '/setup') return route.fulfill({ json: { required: false } });
		if (path === '/auth/me') return route.fulfill({ json: {
			user: { id: 1, username: 'reader', display_name: 'Reader', role: 'user', locale: 'en' }
		} });
		if (path === '/sync/pull') return route.fulfill({ json: {
			cursor: 0, user_books: [], reading_progress: [], highlights: [], bookmarks: [], user_settings: []
		} });
		if (path === '/stats/history') {
			state.requests.push(url.search);
			expect(url.searchParams.get('limit')).toBe('50');
			expect(url.searchParams.get('timezone')).toBeTruthy();
			if (url.searchParams.has('cursor') && state.failNext) {
				state.failNext = false;
				return route.fulfill({ status: 503, json: { title: 'Temporarily unavailable' } });
			}
			const requestedYear = url.searchParams.get('year');
			if (requestedYear === 'all') {
				const response: HistoryPage = {
					year: 0, timezone: url.searchParams.get('timezone')!, items: [], next_cursor: null,
					summary: allSummary()
				};
				return route.fulfill({ json: response });
			}
			const selectedYear = Number(requestedYear);
			const empty = selectedYear !== year;
			const more = url.searchParams.has('cursor');
			const response: HistoryPage = {
				year: selectedYear, timezone: url.searchParams.get('timezone')!,
				items: empty ? [] : more ? [
					row(51), row(52, `${year}-11-12`), row(53, `${year}-10-30`)
				] : Array.from({ length: 50 }, (_, index) => row(index + 1)),
				next_cursor: empty || more ? null : 'next-page',
				summary: summary(selectedYear, empty)
			};
			return route.fulfill({ json: response });
		}
		if (path === '/books/count') return route.fulfill({ json: { count: 60 } });
		if (path === '/version') return route.fulfill({ status: 503, json: {} });
		return route.fulfill({ json: { items: [], next_cursor: null } });
	});
	return state;
}

test('all-history years use horizontal rows and omit empty years', async ({ page }) => {
	await setup(page);
	await page.goto('/stats/history');
	await page.getByRole('combobox', { name: 'Year' }).selectOption('all');
	const panel = page.getByRole('complementary', { name: 'All history summary' });
	await expect(panel.locator('.year-chart-row')).toHaveCount(2);
	await expect(panel.locator('.year-chart-label')).toHaveText([String(year - 1), String(year)]);
	await expect(panel.locator('.year-chart-value')).toHaveText(['1h', '10.3h']);
	await expect(panel.locator('.chart-column')).toHaveCount(0);
	const chartSection = panel.locator('section').filter({ hasText: 'By Year' });
	const headingBox = await chartSection.getByRole('heading', { name: 'By Year', exact: true }).boundingBox();
	const labelBox = await chartSection.locator('.year-chart-label').first().boundingBox();
	const trackBox = await chartSection.locator('.year-chart-track').first().boundingBox();
	expect(headingBox).not.toBeNull();
	expect(labelBox).not.toBeNull();
	expect(trackBox).not.toBeNull();
	expect(labelBox!.x).toBeCloseTo(headingBox!.x, 0);
	expect(trackBox!.x).toBeCloseTo(headingBox!.x, 0);
	const ratios = await panel.locator('.year-chart-row').evaluateAll((rows) => rows.map((row) => {
		const track = row.querySelector('.year-chart-track')!.getBoundingClientRect();
		const bar = row.querySelector('.year-chart-bar')!.getBoundingClientRect();
		return bar.width / track.width;
	}));
	expect(ratios[0]).toBeLessThan(0.02);
	expect(ratios[1]).toBeGreaterThan(0.08);
	expect(ratios[1]).toBeLessThan(0.15);
});

test('history groups months, completes split days, and reuses locally cached pages', async ({ page }) => {
	const state = await setup(page);
	await page.goto('/stats/history');
	await expect(page.getByTestId('history-row')).toHaveCount(50);
	await expect(page.getByText('Read cycle 3', { exact: true })).toBeVisible();
	const panel = page.getByRole('complementary', { name: `${year} Summary` });
	await expect(panel.getByText('60', { exact: true })).toBeVisible();
	await expect(panel.getByText('10 h 20 m', { exact: true })).toBeVisible();
	await expect(panel.locator('.chart-column')).toHaveCount(12);
	await expect(panel.locator('.chart-bar')).toHaveCount(2);
	await expect(panel.locator('.chart-value')).toHaveText(['2h', '8.3h']);
	await expect(panel.locator('.chart-column').first().locator('.chart-value')).toHaveCount(0);
	const monthRatio = await panel.locator('.chart-column').nth(10).evaluate((column) => {
		const track = column.querySelector('.chart-track')!.getBoundingClientRect();
		const bar = column.querySelector('.chart-bar')!.getBoundingClientRect();
		return bar.height / track.height;
	});
	expect(monthRatio).toBeGreaterThan(0.75);
	expect(monthRatio).toBeLessThan(0.9);
	await expect(page.getByText('Day total', { exact: true })).toHaveCount(0);
	await expect(page.getByRole('heading', { name: `Nov ${year}`, exact: true })).toHaveCount(1);
	await expect(page.getByText('52 books · 104 sessions · 8 h 20 m')).toBeVisible();
	await page.getByRole('button', { name: 'Load more history' }).scrollIntoViewIfNeeded();
	await expect(page.getByTestId('history-row')).toHaveCount(53);
	await expect(page.getByText('Day total', { exact: true })).toHaveCount(3);
	await expect(page.getByRole('heading', { name: `Oct ${year}`, exact: true })).toHaveCount(1);
	expect(state.requests).toHaveLength(2);
	await page.reload();
	await expect(page.getByTestId('history-row').first()).toBeAttached();
	const moreButton = page.getByRole('button', { name: 'Load more history' });
	if (await moreButton.count()) await moreButton.scrollIntoViewIfNeeded();
	await expect(page.getByTestId('history-row')).toHaveCount(53);
	expect(state.requests).toHaveLength(2);
});

test('history card contains its heading, search, and year selector without old controls', async ({ page }) => {
	await setup(page);
	await page.goto('/stats/history');
	const history = page.getByRole('region', { name: 'History', exact: true });
	await expect(history).toHaveClass(/\bcard\b/);
	await page.evaluate(() => document.fonts.ready);
	await expect(history).toHaveAttribute('aria-labelledby', 'history-heading');
	const header = history.locator('header').filter({
		has: page.getByRole('heading', { name: 'History', exact: true })
	});
	await expect(header.getByRole('heading', { name: 'History', exact: true })).toBeVisible();
	const search = header.getByRole('searchbox', { name: 'Search History', exact: true });
	await expect(search).toHaveAttribute('type', 'search');
	await expect(search).toBeVisible();
	const yearSelect = header.getByRole('combobox', { name: 'Year', exact: true });
	await expect(yearSelect).toBeVisible();
	await expect(yearSelect).toHaveValue(String(year));
	await expect(page.getByRole('button', {
		name: /^(Previous year|Next year|Go|Refresh)$/i
	})).toHaveCount(0);
	await expect(page.getByText(/^Newest first · Days in /)).toHaveCount(0);
	await expect(history.getByTestId('history-row')).toHaveCount(50);
	const cardBox = await history.boundingBox();
	const headerBox = await header.boundingBox();
	const firstRowBox = await history.getByTestId('history-row').first().boundingBox();
	expect(cardBox).not.toBeNull();
	expect(headerBox).not.toBeNull();
	expect(firstRowBox).not.toBeNull();
	expect(headerBox!.x).toBeGreaterThanOrEqual(cardBox!.x);
	expect(headerBox!.y).toBeGreaterThanOrEqual(cardBox!.y);
	expect(headerBox!.x + headerBox!.width).toBeLessThanOrEqual(cardBox!.x + cardBox!.width);
	expect(firstRowBox!.y).toBeGreaterThanOrEqual(headerBox!.y + headerBox!.height);
	await expect.poll(() => history.evaluate((element) => {
		const style = getComputedStyle(element);
		return Number.parseFloat(style.borderTopWidth) > 0 && style.borderTopStyle !== 'none';
	})).toBe(true);
});

test('year summary text is readable and fits at desktop and mobile widths', async ({ page }) => {
	await setup(page);
	for (const width of [1280, 1100, 390]) {
		await page.setViewportSize({ width, height: 844 });
		await page.goto('/stats/history');
		const panel = page.getByRole('complementary', { name: `${year} Summary` });
		await expect(panel).toBeVisible();
		await expect(panel.getByRole('table')).toHaveCount(0);
		await page.evaluate(() => document.fonts.ready);
		for (const selector of ['h3', '.total-grid dt', '.records dt', '.records strong']) {
			const size = await panel.locator(selector).first().evaluate((element) =>
				Number.parseFloat(getComputedStyle(element).fontSize)
			);
			expect(size).toBeGreaterThanOrEqual(12);
		}
		expect(await panel.locator('.chart-column span').first().evaluate((element) =>
			Number.parseFloat(getComputedStyle(element).fontSize)
		)).toBeGreaterThanOrEqual(10);
		expect(await panel.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(true);
		expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
		await expect.poll(() => panel.locator('.chart-column span').evaluateAll((elements) => {
			const labels = elements.map((element) => {
				const range = document.createRange();
				range.selectNodeContents(element);
				const { left, right } = range.getBoundingClientRect();
				return { left, right };
			});
			return labels.every((label, index) => index === 0 || label.left >= labels[index - 1].right);
		})).toBe(true);
	}
});

test('history search loads later pages and matches titles and authors without filtering the summary', async ({ page }) => {
	const state = await setup(page);
	await page.goto('/stats/history');
	const history = page.getByRole('region', { name: 'History', exact: true });
	const search = history.getByRole('searchbox', { name: 'Search History', exact: true });
	const rows = history.getByTestId('history-row');
	const panel = page.getByRole('complementary', { name: `${year} Summary` });
	await expect(rows).toHaveCount(50);
	expect(state.requests).toHaveLength(1);
	await search.fill('hIsToRy BoOk 53');
	await expect(rows).toHaveCount(1);
	await expect(rows.getByRole('link', { name: 'History book 53', exact: true })).toBeVisible();
	expect(state.requests).toHaveLength(2);
	expect(new URLSearchParams(state.requests[1]).get('cursor')).toBe('next-page');
	await expect(panel.getByText('60', { exact: true })).toBeVisible();
	await expect(panel.getByText('10 h 20 m', { exact: true })).toBeVisible();
	await search.fill('aUtHoR 51');
	await expect(rows).toHaveCount(1);
	await expect(rows.getByRole('link', { name: 'History book 51', exact: true })).toBeVisible();
	await search.fill('no matching title or author');
	await expect(rows).toHaveCount(0);
	await expect(history.getByText('No history matches your search.', { exact: true })).toBeVisible();
	await expect(panel.getByText('60', { exact: true })).toBeVisible();
	await search.fill('');
	await expect(rows).toHaveCount(53);
	await expect(history.getByText('No history matches your search.', { exact: true })).toHaveCount(0);
	expect(state.requests).toHaveLength(2);
});

test('failed next page is retryable without losing rows; year switching shows empty state', async ({ page }) => {
	const state = await setup(page);
	state.failNext = true;
	await page.goto('/stats/history');
	await expect(page.getByTestId('history-row')).toHaveCount(50);
	await page.getByRole('button', { name: 'Load more history' }).scrollIntoViewIfNeeded();
	await expect(page.getByRole('alert')).toBeVisible();
	await expect(page.getByTestId('history-row')).toHaveCount(50);
	await page.getByRole('button', { name: 'Try again', exact: true }).click();
	await expect(page.getByTestId('history-row')).toHaveCount(53);
	await page.getByRole('combobox', { name: 'Year', exact: true }).selectOption(String(year - 1));
	await expect(page.getByText(`No reading sessions in ${year - 1}.`)).toBeVisible();
	await expect(page.getByTestId('history-row')).toHaveCount(0);
	await expect(page.getByRole('complementary', { name: `${year - 1} Summary` })).toBeVisible();
});

test('history fits mobile and exposes accessible content', async ({ page }) => {
	await setup(page);
	await page.setViewportSize({ width: 390, height: 844 });
	await page.goto('/stats/history');
	await expect(page.getByTestId('history-row')).toHaveCount(50);
	const history = page.getByRole('region', { name: 'History', exact: true });
	const search = history.getByRole('searchbox', { name: 'Search History', exact: true });
	const yearSelect = history.getByRole('combobox', { name: 'Year', exact: true });
	await expect(search).toBeVisible();
	await expect(yearSelect).toBeVisible();
	await search.fill('AUTHOR 53');
	await expect(history.getByTestId('history-row')).toHaveCount(1);
	await expect(history.getByTestId('history-row').getByRole('link', { name: 'History book 53', exact: true })).toBeVisible();
	await search.fill('');
	await expect(history.getByTestId('history-row')).toHaveCount(53);
	expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
	for (const theme of ['light', 'dark']) {
		await page.evaluate((value) => { document.documentElement.dataset.theme = value; }, theme);
		// Cover artwork is decorative; each title has a separate accessible link.
		const result = await new AxeBuilder({ page }).include('.history').exclude('.cover-link').analyze();
		expect(result.violations.map(({ id, nodes }) => ({ id, targets: nodes.map((node) => node.target) }))).toEqual([]);
	}
	await yearSelect.selectOption(String(year - 1));
	await expect(page.getByText(`No reading sessions in ${year - 1}.`)).toBeVisible();
	expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
	// Narrow layouts keep the document as the only scroll container.
	expect(await page.evaluate(() => getComputedStyle(document.querySelector('.waterfall')!).overflowY)).toBe('visible');
});

test('desktop keeps the toolbar and year summary fixed while only the list scrolls', async ({ page }) => {
	await setup(page);
	await page.setViewportSize({ width: 1280, height: 800 });
	await page.goto('/stats/history');
	await expect(page.getByTestId('history-row')).toHaveCount(50);
	const history = page.getByRole('region', { name: 'History', exact: true });
	const toolbar = history.locator('header').filter({
		has: page.getByRole('heading', { name: 'History', exact: true })
	});
	const panel = page.getByRole('complementary', { name: `${year} Summary` });
	const list = history.locator('.waterfall');
	const toolbarBox = await toolbar.boundingBox();
	const panelBox = await panel.boundingBox();
	expect(toolbarBox).not.toBeNull();
	expect(panelBox).not.toBeNull();
	// The card matches the viewport, so the document itself never scrolls.
	await expect.poll(() => page.evaluate(() => document.documentElement.scrollHeight - window.innerHeight))
		.toBeLessThanOrEqual(1);
	await list.evaluate((element) => { element.scrollTop = 600; });
	await expect.poll(() => list.evaluate((element) => element.scrollTop)).toBeGreaterThan(0);
	const scrolledToolbarBox = await toolbar.boundingBox();
	const scrolledPanelBox = await panel.boundingBox();
	expect(scrolledToolbarBox!.y).toBeCloseTo(toolbarBox!.y, 0);
	expect(scrolledPanelBox!.y).toBeCloseTo(panelBox!.y, 0);
	expect(await page.evaluate(() => window.scrollY)).toBe(0);
	// Month headings stay pinned at the top of the scrolling list.
	const november = history.getByRole('heading', { name: `Nov ${year}`, exact: true });
	await expect.poll(async () => {
		const listBox = await list.boundingBox();
		const headingBox = await november.boundingBox();
		return Math.abs(headingBox!.y - listBox!.y);
	}).toBeLessThanOrEqual(1);
	// The intersection observer prefetches against the list, not the viewport.
	await list.evaluate((element) => { element.scrollTop = element.scrollHeight; });
	await expect(page.getByTestId('history-row')).toHaveCount(53);
});
