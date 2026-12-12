import { expect, test, type Page } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import type { HeatmapStats } from '#lib/stats/reading-types.js';
import type { SectionResponse } from '#lib/stats/recent-activity-types.js';

const VIEWER_ZONE = 'America/New_York';

/** Pinned page clock: Monday, 2 March 2026 at noon in the viewer zone. */
const FIXED_AT = new Date('2026-03-02T17:00:00Z');
const DAY_MS = 86_400_000;

interface SectionQuery {
	year: number;
	month: number;
	timezone: string;
}

test.use({ timezoneId: VIEWER_ZONE });

/** The calendar date the pinned page clock reports in the viewer zone. */
function viewerToday(): string {
	const parts = new Intl.DateTimeFormat('en-CA', {
		timeZone: VIEWER_ZONE, year: 'numeric', month: '2-digit', day: '2-digit'
	}).formatToParts(FIXED_AT);
	const part = (type: Intl.DateTimeFormatPartTypes) => parts.find((item) => item.type === type)?.value ?? '';
	return `${part('year')}-${part('month')}-${part('day')}`;
}

function dayNumber(date: string): number {
	return Math.round(Date.parse(`${date}T00:00:00Z`) / DAY_MS);
}

function isoDate(day: number): string {
	return new Date(day * DAY_MS).toISOString().slice(0, 10);
}

function addDays(date: string, days: number): string {
	return isoDate(dayNumber(date) + days);
}

function pad2(value: number): string {
	return String(value).padStart(2, '0');
}

function pad4(value: number): string {
	return String(value).padStart(4, '0');
}

/** The inclusive calendar span the section derives from a year and a month (0 = all year). */
function sectionSpan(year: number, month: number): { from: string; to: string } {
	if (month === 0) return { from: `${pad4(year)}-01-01`, to: `${pad4(year)}-12-31` };
	const from = `${pad4(year)}-${pad2(month)}-01`;
	const nextMonth = month === 12 ? `${pad4(year + 1)}-01-01` : `${pad4(year)}-${pad2(month + 1)}-01`;
	return { from, to: addDays(nextMonth, -1) };
}

function sectionQuery(url: URL): SectionQuery {
	const params = url.searchParams;
	return {
		year: Number(params.get('year')),
		month: Number(params.get('month') ?? 0),
		timezone: params.get('timezone') ?? ''
	};
}

/** Every query parameter in wire order, so extra or renamed parameters fail the assertion. */
function parameters(url: URL): [string, string | null][] {
	return [...url.searchParams.entries()];
}

async function authenticate(page: Page, locale = 'en') {
	await page.route('**/api/v1/stats/reading/section?*', (route) =>
		route.fulfill({ json: sectionStats(sectionQuery(new URL(route.request().url()))) }));
	await page.route('**/api/v1/libraries?*', (route) => route.fulfill({ json: { items: [], next_cursor: null } }));
	await page.route('**/api/v1/shelves?*', (route) => route.fulfill({ json: { items: [], next_cursor: null } }));
	await page.route('**/api/v1/sync/pull?*', (route) => route.fulfill({ json: {
		cursor: 0, user_books: [], reading_progress: [], highlights: [], user_settings: []
	} }));
	await page.route('**/api/v1/setup', (route) => route.fulfill({ json: { required: false } }));
	await page.route('**/api/v1/auth/me', (route) => route.fulfill({
		json: { user: { id: 1, username: 'reader', display_name: 'Reader', role: 'user', locale } }
	}));
}

function sectionStats(query: SectionQuery, empty = false): SectionResponse {
	const today = viewerToday();
	const { from, to } = sectionSpan(query.year, query.month);
	const dayCount = dayNumber(to) - dayNumber(from) + 1;
	const weekdays = empty ? Array(7).fill(0) : [21600, 3600, 0, 7200, 0, 0, 0];
	const hours = Array(24).fill(0);
	if (!empty) {
		hours[0] = 21600;
		hours[6] = 7200;
		hours[23] = 3600;
	}
	return {
		year: query.year, month: query.month, from, to, timezone: query.timezone,
		summary: {
			active_seconds: empty ? 0 : 5400, session_count: empty ? 0 : 3, books: empty ? 0 : 2,
			active_days: empty ? 0 : 2, avg_active_day_seconds: empty ? 0 : 2700,
			previous: { active_seconds: empty ? 0 : 3600, session_count: empty ? 0 : 2, books: empty ? 0 : 1, active_days: empty ? 0 : 1 }
		},
		daily: Array.from({ length: dayCount }, (_, index) => {
			const date = isoDate(dayNumber(from) + index);
			const seconds = empty || date !== today ? 0 : 5400;
			return {
				date, active_seconds: seconds,
				books: seconds ? [
					{ book_id: 11, active_seconds: 3600 }, { book_id: 12, active_seconds: 1800 }
				] : []
			};
		}),
		books: empty ? [] : [
			{
				book_id: 11, title: 'Recent book', cover_url: null,
				last_read: today, last_session_at: FIXED_AT.getTime() - 2 * 3_600_000, active_seconds: 3600,
				session_count: 2, active_days: 1, previous_active_seconds: 1800
			},
			{
				book_id: 12, title: 'Older book', cover_url: null,
				last_read: addDays(today, -10), last_session_at: FIXED_AT.getTime() - 10 * DAY_MS, active_seconds: 1800,
				session_count: 1, active_days: 1, previous_active_seconds: 1800
			},
			{
				book_id: 14, title: 'Plain book', cover_url: null,
				last_read: addDays(today, -3), last_session_at: FIXED_AT.getTime(), active_seconds: 0,
				session_count: 1, active_days: 1, previous_active_seconds: 0
			}
		],
		weekdays, hours
	};
}

function heatmapStats(year: number, empty = false): HeatmapStats {
	const calendarYear = pad4(year);
	const daily: HeatmapStats['daily'] = [];
	for (const date = new Date(`${calendarYear}-01-01T00:00:00Z`); date.getUTCFullYear() === year; date.setUTCDate(date.getUTCDate() + 1)) {
		const key = date.toISOString().slice(0, 10);
		const seconds = empty ? 0 : key.endsWith('01-01') ? 21600 : key.endsWith('01-02') ? 3600 : key.endsWith('02-29') ? 7200 : 0;
		daily.push({ date: key, active_seconds: seconds, session_count: seconds ? 1 : 0 });
	}
	return {
		year, timezone: VIEWER_ZONE, daily,
		books: empty ? { read: 0, read_and_reading: 0 } : { read: 4, read_and_reading: 5 }
	};
}

test('reading heatmap exposes exact chart summaries and a bounded year filter', async ({ page }) => {
	test.setTimeout(60_000);
	await authenticate(page);
	const requests: URL[] = [];
	await page.route('**/api/v1/stats/reading/heatmap?*', (route) => {
		const url = new URL(route.request().url());
		requests.push(url);
		return route.fulfill({ json: heatmapStats(Number(url.searchParams.get('year'))) });
	});
	await page.goto('/stats/reading');
	const heatmap = page.getByRole('region', { name: 'Reading Heatmap', exact: true });
	await expect(heatmap.getByText('Reading Days', { exact: true })).toBeVisible();
	expect(requests).toHaveLength(1);
	expect([...requests[0].searchParams.keys()]).toEqual(['year', 'timezone']);
	expect(requests[0].searchParams.get('timezone')).toBe('America/New_York');
	await expect(page.getByLabel('From', { exact: true })).toHaveCount(0);
	await heatmap.getByLabel('Year', { exact: true }).selectOption('2024');
	await expect(heatmap.getByText('Reading Hours', { exact: true }).locator('..')).toContainText('9.00 h');
	await expect(heatmap.getByText('Average Time per Reading Day', { exact: true }).locator('..')).toContainText('3.00 h');
	await expect(heatmap.getByText('Average Time per Day', { exact: true }).locator('..')).toContainText('0.02 h');
	await expect(heatmap.getByText('Reading Days', { exact: true }).locator('..')).toContainText('3');
	await expect(heatmap.getByText('Books Read', { exact: true }).locator('..')).toContainText('4');
	await expect(heatmap.getByText('Books Reading', { exact: true }).locator('..')).toContainText('5');
	await expect(heatmap.locator('rect[data-date]')).toHaveCount(366);
	await expect(heatmap.locator('rect[data-date="2024-02-29"]')).toHaveAttribute('data-seconds', '7200');
	await expect(heatmap.getByText('Daily reading details', { exact: true })).toHaveCount(0);
	expect(requests).toHaveLength(2);
	await heatmap.getByLabel('Year', { exact: true }).selectOption('2023');
	await expect(heatmap.getByLabel('Year', { exact: true })).toHaveValue('2023');
	await expect(heatmap.getByText('Reading Hours', { exact: true }).locator('..')).toContainText('7.00 h');
	await heatmap.getByLabel('Year', { exact: true }).selectOption('2024');
	await expect(heatmap.getByText('Reading Hours', { exact: true }).locator('..')).toContainText('9.00 h');
	expect(requests).toHaveLength(3);
	const accessibility = await new AxeBuilder({ page }).include('main').analyze();
	expect(accessibility.violations).toEqual([]);
	await page.setViewportSize({ width: 390, height: 844 });
	expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
	await heatmap.getByLabel('Year', { exact: true }).selectOption('1');
	await expect(heatmap.getByText('Reading Hours', { exact: true }).locator('..')).toContainText('7.00 h');
	expect(requests.at(-1)?.searchParams.get('year')).toBe('0001');
	await expect(heatmap.getByLabel('Year', { exact: true })).toHaveValue('1');
	await expect(heatmap.getByRole('button', { name: /^(Previous year|Next year)$/ })).toHaveCount(0);
});

test('reading heatmap recovers from failures and shows empty and localized results', async ({ page }) => {
	await authenticate(page, 'zh');
	let calls = 0;
	await page.route('**/api/v1/stats/reading/heatmap?*', (route) => {
		calls++;
		if (calls === 1) return route.abort('failed');
		const year = Number(new URL(route.request().url()).searchParams.get('year'));
		return route.fulfill({ json: heatmapStats(year, true) });
	});
	await page.goto('/stats/reading');
	await expect(page.getByRole('alert')).toHaveCount(1);
	await page.getByRole('region', { name: '阅读热力图', exact: true }).getByRole('button', { name: '重试', exact: true }).click();
	await expect(page.getByRole('alert')).toHaveCount(0);
	const heatmap = page.getByRole('region', { name: '阅读热力图', exact: true });
	await expect(heatmap).toBeVisible();
	await expect(heatmap.getByText('每日阅读详情', { exact: true })).toHaveCount(0);
	expect(calls).toBe(2);
});

test('reading section renders a cover gallery, time delta and focus-linked timeline', async ({ page }) => {
	await page.clock.setFixedTime(FIXED_AT);
	await authenticate(page);
	const requests: URL[] = [];
	await page.route('**/api/v1/stats/reading/section?*', (route) => {
		const url = new URL(route.request().url());
		requests.push(url);
		return route.fulfill({ json: sectionStats(sectionQuery(url)) });
	});
	await page.goto('/stats/reading');
	const panel = page.getByRole('region', { name: 'Reading Section', exact: true });
	const heading = panel.getByRole('heading', { name: 'Reading Section', exact: true });
	await expect(heading).toBeVisible();
	await expect(heading.locator('..')).toContainText('March 2026');
	await expect.poll(() => requests.length).toBe(1);
	expect(parameters(requests[0])).toEqual([
		['year', '2026'], ['month', '3'], ['timezone', VIEWER_ZONE]
	]);
	const yearSelect = panel.getByLabel('Year', { exact: true });
	const monthSelect = panel.getByLabel('Month', { exact: true });
	await expect(yearSelect).toHaveValue('2026');
	await expect(monthSelect).toHaveValue('3');
	await expect(monthSelect.locator('option')).toHaveCount(13);
	await expect(monthSelect.locator('option').first()).toHaveText('All');
	await expect(monthSelect.locator('option').nth(1)).toHaveText('Jan');
	const summary = panel.getByLabel('Recent reading summary', { exact: true });
	await expect(summary.getByText('Time Total', { exact: true }).locator('..')).toContainText('1.50 h');
	await expect(summary.getByText('Days', { exact: true }).locator('..')).toContainText('2');
	await expect(summary.getByText('Time Average', { exact: true }).locator('..')).toContainText('0.75 h');
	await expect(summary.getByText('Sessions', { exact: true }).locator('..')).toContainText('3');
	await expect(panel.getByTestId('recent-time-delta')).toContainText('+0.50 h');
	await expect(panel.getByTestId('recent-time-delta')).toContainText('↑ 50%');
	await expect(panel.getByRole('heading', { name: 'Reading Timeline', exact: true })).toBeVisible();
	await expect(panel.getByRole('heading', { name: 'Weekdays', exact: true })).toBeVisible();
	await expect(panel.getByRole('heading', { name: 'Hours', exact: true })).toBeVisible();
	await expect(panel.getByRole('img', { name: 'Weekdays', exact: true })).toBeVisible();
	await expect(panel.getByRole('img', { name: 'Hours', exact: true })).toBeVisible();
	await expect(panel.getByLabel('Year', { exact: true })).toHaveCount(1);
	await expect(panel.getByLabel('Month', { exact: true })).toHaveCount(1);
	await expect(panel.locator('.weekday-chart rect title')).toHaveText([
		'Monday: 6.00 h', 'Tuesday: 1.00 h', 'Wednesday: 0.00 h', 'Thursday: 2.00 h',
		'Friday: 0.00 h', 'Saturday: 0.00 h', 'Sunday: 0.00 h'
	]);
	await expect(panel.locator('.hour-chart path title')).toHaveText([
		'24:00–1:00: 6.00 h', '6:00–7:00: 2.00 h', '23:00–24:00: 1.00 h'
	]);
	const gallery = panel.getByRole('group', { name: 'Reading books', exact: true });
	await expect(gallery.getByRole('button', { name: 'All Books', exact: true })).toHaveAttribute('aria-pressed', 'true');
	const recentButton = gallery.getByRole('button', { name: 'Show Recent book', exact: true });
	await expect(recentButton).toHaveAttribute('aria-pressed', 'false');
	const allRects = panel.locator('rect[data-book-id="all"]');
	await expect(allRects.first()).toHaveAttribute('fill', 'var(--chart-accent)');
	await expect(panel.getByRole('group', { name: 'Daily reading time, focused versus other books' })).toBeVisible();
	const timelineSection = panel.locator('section[aria-labelledby="recent-timeline-heading"]');
	await timelineSection.scrollIntoViewIfNeeded();
	const sectionBox = await timelineSection.boundingBox();
	expect(sectionBox).not.toBeNull();
	// The second bucket is the pinned "today" (2 March), the only day with recorded reading.
	await panel.locator('svg rect[fill="transparent"]').nth(1).hover();
	const tooltip = panel.getByRole('tooltip');
	await expect(tooltip).toBeVisible();
	await expect(tooltip).toContainText('1.50 h');
	expect(await timelineSection.boundingBox()).toEqual(sectionBox);

	await recentButton.click();
	await expect(recentButton).toHaveAttribute('aria-pressed', 'true');
	await expect(gallery.getByRole('button', { name: 'All Books', exact: true })).toHaveAttribute('aria-pressed', 'false');
	await expect(summary.getByText('Time Total', { exact: true }).locator('..')).toContainText('1.00 h');
	await expect(summary.getByText('Sessions', { exact: true }).locator('..')).toContainText('2');
	await expect(panel.getByTestId('recent-time-delta')).toContainText('+0.50 h');
	await expect(panel.getByTestId('recent-time-delta')).toContainText('↑ 100%');
	await expect(panel.locator('rect[data-book-id="11"]').first()).toHaveAttribute('fill', 'var(--chart-accent)');
	await expect(panel.locator('rect[data-book-id="others"]').first()).toHaveAttribute('fill', 'var(--chart-level-1)');

	await recentButton.click();
	await expect(gallery.getByRole('button', { name: 'All Books', exact: true })).toHaveAttribute('aria-pressed', 'true');
	await expect(summary.getByText('Time Total', { exact: true }).locator('..')).toContainText('1.50 h');
	await expect(panel.locator('rect[data-book-id="others"]')).toHaveCount(0);

	await monthSelect.selectOption('0');
	await expect.poll(() => requests.length).toBe(2);
	expect(parameters(requests[1])).toEqual([
		['year', '2026'], ['month', '0'], ['timezone', VIEWER_ZONE]
	]);
	await expect(monthSelect).toHaveValue('0');
	await expect(heading.locator('..')).toContainText('2026');
	await expect(panel.locator('section[aria-labelledby="recent-timeline-heading"] svg')).toBeVisible();

	await yearSelect.selectOption('2025');
	await expect.poll(() => requests.length).toBe(3);
	expect(parameters(requests[2])).toEqual([
		['year', '2025'], ['month', '0'], ['timezone', VIEWER_ZONE]
	]);
	await expect(panel.getByText('No reading activity in this period.', { exact: true })).toBeVisible();
	expect(requests).toHaveLength(3);
	const accessibility = await new AxeBuilder({ page }).include('main').analyze();
	expect(accessibility.violations).toEqual([]);
});

test('reading section recovers from a failed request and shows its empty state', async ({ page }) => {
	await page.clock.setFixedTime(FIXED_AT);
	await authenticate(page);
	let calls = 0;
	await page.route('**/api/v1/stats/reading/section?*', (route) => {
		calls++;
		if (calls === 1) return route.abort('failed');
		return route.fulfill({ json: sectionStats(sectionQuery(new URL(route.request().url())), true) });
	});
	await page.goto('/stats/reading');
	const panel = page.getByRole('region', { name: 'Reading Section', exact: true });
	await expect(panel.getByRole('alert')).toBeVisible();
	await panel.getByRole('button', { name: 'Try again', exact: true }).click();
	await expect(panel.getByRole('alert')).toHaveCount(0);
	await expect(panel.getByText("You haven't recorded any reading in this period.", { exact: true })).toBeVisible();
	await expect(panel.getByText('No data', { exact: true })).toBeVisible();
	await expect(panel.getByText('No reading activity in this period.', { exact: true })).toBeVisible();
	expect(calls).toBe(2);
});
