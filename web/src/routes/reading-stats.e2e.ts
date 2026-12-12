import { expect, test, type Page } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import type { ReadingStats } from '#lib/stats/reading-types.js';
import type { RecentResponse } from '#lib/stats/recent-activity-types.js';
import type { PeriodUnit } from '#lib/stats/periods.js';

const VIEWER_ZONE = 'America/New_York';

/** Pinned page clock: Monday, 2 March 2026 at noon in the viewer zone. */
const FIXED_AT = new Date('2026-03-02T17:00:00Z');
const DAY_MS = 86_400_000;

interface RecentQuery {
	unit: PeriodUnit;
	anchor: string;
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

/** ISO Monday of the week containing a date, which is the anchor boundary for unit=week. */
function weekAnchor(date: string): string {
	return addDays(date, -((((dayNumber(date) + 3) % 7) + 7) % 7));
}

/** The period start the panel derives from a date: Monday, the 1st, or January 1st. */
function periodAnchor(unit: string, date: string): string {
	switch (unit) {
		case 'week': return weekAnchor(date);
		case 'year': return `${date.slice(0, 4)}-01-01`;
		default: return `${date.slice(0, 7)}-01`;
	}
}

function periodEnd(unit: string, anchor: string): string {
	if (unit === 'week') return addDays(anchor, 6);
	if (unit === 'year') return `${anchor.slice(0, 4)}-12-31`;
	const [year, month] = anchor.split('-').map(Number);
	return isoDate(Math.round(Date.UTC(year, month, 1) / DAY_MS) - 1);
}

function recentQuery(url: URL): RecentQuery {
	const params = url.searchParams;
	return {
		unit: (params.get('unit') ?? 'month') as PeriodUnit,
		anchor: params.get('anchor') ?? '',
		timezone: params.get('timezone') ?? ''
	};
}

/** Every query parameter in wire order, so extra or renamed parameters fail the assertion. */
function parameters(url: URL): [string, string | null][] {
	return [...url.searchParams.entries()];
}

async function authenticate(page: Page, locale = 'en') {
	await page.route('**/api/v1/stats/reading/recent?*', (route) =>
		route.fulfill({ json: recentStats(recentQuery(new URL(route.request().url()))) }));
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

function recentStats(query: RecentQuery, empty = false): RecentResponse {
	const today = viewerToday();
	const to = periodEnd(query.unit, query.anchor);
	const dayCount = dayNumber(to) - dayNumber(query.anchor) + 1;
	return {
		unit: query.unit, anchor: query.anchor, from: query.anchor, to, timezone: query.timezone,
		summary: {
			active_seconds: empty ? 0 : 5400, session_count: empty ? 0 : 3, books: empty ? 0 : 2,
			active_days: empty ? 0 : 2, avg_active_day_seconds: empty ? 0 : 2700,
			previous: { active_seconds: empty ? 0 : 3600, session_count: empty ? 0 : 2, books: empty ? 0 : 1, active_days: empty ? 0 : 1 }
		},
		daily: Array.from({ length: dayCount }, (_, index) => {
			const date = isoDate(dayNumber(query.anchor) + index);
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
		]
	};
}

function stats(year: number, empty = false): ReadingStats {
	const calendarYear = String(year).padStart(4, '0');
	const daily: ReadingStats['daily'] = [];
	for (const date = new Date(`${calendarYear}-01-01T00:00:00Z`); date.getUTCFullYear() === year; date.setUTCDate(date.getUTCDate() + 1)) {
		const key = date.toISOString().slice(0, 10);
		const seconds = empty ? 0 : key.endsWith('01-01') ? 21600 : key.endsWith('01-02') ? 3600 : key.endsWith('02-29') ? 7200 : 0;
		daily.push({ date: key, active_seconds: seconds, session_count: seconds ? 1 : 0 });
	}
	return {
		year, timezone: 'America/New_York', daily,
		hours: empty ? [] : [
			{ month: 1, hour: 0, active_seconds: 21600, session_count: 1 },
			{ month: 1, hour: 23, active_seconds: 3600, session_count: 1 },
			...(year === 2024 ? [{ month: 2, hour: 6, active_seconds: 7200, session_count: 1 }] : [])
		],
		books: empty ? { read: 0, read_and_reading: 0 } : { read: 4, read_and_reading: 5 },
		completions: empty ? [] : [0, 5, 10].map((days, index) => ({
			book_id: index + 1, title: `Completed book ${index + 1}`,
			started_on: `${calendarYear}-01-01`, finished_on: `${calendarYear}-01-${String(days + 1).padStart(2, '0')}`, days,
			first_session_on: `${calendarYear}-01-01`,
			progress: [
				{ days: 0, percentage: 0.2, recorded_on: `${calendarYear}-01-01` },
				{ days, percentage: 1, recorded_on: `${calendarYear}-01-${String(days + 1).padStart(2, '0')}` }
			]
		}))
	};
}

test('reading cards share yearly data, filter independently and expose exact chart summaries', async ({ page }) => {
	test.setTimeout(60_000);
	await authenticate(page);
	const requests: URL[] = [];
	await page.route('**/api/v1/stats/reading?*', (route) => {
		const url = new URL(route.request().url());
		requests.push(url);
		return route.fulfill({ json: stats(Number(url.searchParams.get('year'))) });
	});
	await page.goto('/stats/reading');
	const heatmap = page.getByRole('region', { name: 'Reading Heatmap', exact: true });
	const weekdaysCard = page.getByRole('region', { name: 'Weekdays', exact: true });
	const hoursCard = page.getByRole('region', { name: 'Hours', exact: true });
	await expect(weekdaysCard.getByLabel('Month', { exact: true }).locator('option').first()).toHaveText('All');
	await expect(hoursCard.getByLabel('Month', { exact: true }).locator('option').nth(1)).toHaveText('Jan');
	const titleBox = await hoursCard.locator('h2').boundingBox();
	const yearSelectBox = await hoursCard.getByLabel('Year', { exact: true }).boundingBox();
	const monthSelectBox = await hoursCard.getByLabel('Month', { exact: true }).boundingBox();
	expect(titleBox && yearSelectBox && monthSelectBox &&
		Math.abs(titleBox.y + titleBox.height / 2 - yearSelectBox.y - yearSelectBox.height / 2) < 2 &&
		Math.abs(yearSelectBox.y + yearSelectBox.height / 2 - monthSelectBox.y - monthSelectBox.height / 2) < 2).toBe(true);
	await expect(heatmap.getByText('Reading Days', { exact: true })).toBeVisible();
	expect(requests).toHaveLength(1);
	expect([...requests[0].searchParams.keys()]).toEqual(['year', 'timezone']);
	expect(requests[0].searchParams.get('timezone')).toBe('America/New_York');
	await expect(page.getByLabel('From', { exact: true })).toHaveCount(0);
	await heatmap.getByLabel('Year', { exact: true }).selectOption('2024');
	await expect(heatmap.getByText('Reading Hours', { exact: true }).locator('..')).toContainText('9 h');
	await expect(heatmap.getByText('Average Time per Reading Day', { exact: true }).locator('..')).toContainText('3 h');
	await expect(heatmap.getByText('Average Time per Day', { exact: true }).locator('..')).toContainText('0.02 h');
	await expect(heatmap.getByText('Reading Days', { exact: true }).locator('..')).toContainText('3');
	await expect(heatmap.getByText('Books Read', { exact: true }).locator('..')).toContainText('4');
	await expect(heatmap.getByText('Books Reading', { exact: true }).locator('..')).toContainText('5');
	await expect(heatmap.locator('rect[data-date]')).toHaveCount(366);
	await expect(heatmap.locator('rect[data-date="2024-02-29"]')).toHaveAttribute('data-seconds', '7200');
	await expect(page.getByText('Days follow your time zone', { exact: false })).toHaveCount(0);
	await expect(heatmap.getByText('Daily reading details', { exact: true })).toHaveCount(0);
	await expect(weekdaysCard.getByLabel('Year', { exact: true })).not.toHaveValue('2024');
	await expect(hoursCard.getByLabel('Year', { exact: true })).not.toHaveValue('2024');
	await weekdaysCard.getByLabel('Year', { exact: true }).selectOption('2024');
	await hoursCard.getByLabel('Year', { exact: true }).selectOption('2024');
	expect(requests).toHaveLength(2);
	await expect(weekdaysCard.getByRole('img', { name: 'Weekdays', exact: true })).toBeVisible();
	await expect(hoursCard.getByRole('img', { name: 'Hours', exact: true })).toBeVisible();
	await expect(hoursCard.locator('.hour-label')).toHaveText([
		'24', ...Array.from({ length: 23 }, (_, index) => String(index + 1))
	]);
	await expect(hoursCard.locator('.hour-chart path title')).toHaveText([
		'24:00–1:00: 6 h', '6:00–7:00: 2 h', '23:00–24:00: 1 h'
	]);
	const weekdayBox = await weekdaysCard.boundingBox();
	const hoursBox = await hoursCard.boundingBox();
	expect(weekdayBox && hoursBox && Math.abs(weekdayBox.y - hoursBox.y) < 2 && hoursBox.x > weekdayBox.x).toBe(true);
	await expect(weekdaysCard.getByText('Reading hours by weekday', { exact: true })).toHaveCount(0);
	await expect(hoursCard.getByText('Reading hours by time range', { exact: true })).toHaveCount(0);
	await expect(weekdaysCard.locator('.weekday-chart rect title')).toHaveText([
		'Monday: 6 h', 'Tuesday: 1 h', 'Wednesday: 0 h', 'Thursday: 2 h',
		'Friday: 0 h', 'Saturday: 0 h', 'Sunday: 0 h'
	]);
	await hoursCard.getByLabel('Month', { exact: true }).selectOption('2');
	await expect(hoursCard.locator('.hour-chart path title')).toHaveText(['6:00–7:00: 2 h']);
	await expect(weekdaysCard.getByLabel('Month', { exact: true })).toHaveValue('0');
	await hoursCard.getByLabel('Month', { exact: true }).selectOption('3');
	await expect(hoursCard.getByText('No reading recorded in this period.')).toBeVisible();
	await expect(heatmap.getByText('Reading Hours', { exact: true }).locator('..')).toContainText('9 h');
	expect(requests).toHaveLength(2);
	await heatmap.getByLabel('Year', { exact: true }).selectOption('2023');
	await expect(heatmap.getByLabel('Year', { exact: true })).toHaveValue('2023');
	await expect(heatmap.getByText('Reading Hours', { exact: true }).locator('..')).toContainText('7 h');
	await heatmap.getByLabel('Year', { exact: true }).selectOption('2024');
	await expect(heatmap.getByText('Reading Hours', { exact: true }).locator('..')).toContainText('9 h');
	await expect(weekdaysCard.getByLabel('Year', { exact: true })).toHaveValue('2024');
	await expect(hoursCard.getByLabel('Year', { exact: true })).toHaveValue('2024');
	expect(requests).toHaveLength(3);
	const accessibility = await new AxeBuilder({ page }).include('main').analyze();
	expect(accessibility.violations).toEqual([]);
	await page.setViewportSize({ width: 390, height: 844 });
	expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
	const mobileWeekdayBox = await weekdaysCard.boundingBox();
	const mobileHoursBox = await hoursCard.boundingBox();
	expect(mobileWeekdayBox && mobileHoursBox && mobileHoursBox.y >= mobileWeekdayBox.y + mobileWeekdayBox.height).toBe(true);
	await heatmap.getByLabel('Year', { exact: true }).selectOption('1');
	await expect(heatmap.getByText('Reading Hours', { exact: true }).locator('..')).toContainText('7 h');
	expect(requests.at(-1)?.searchParams.get('year')).toBe('0001');
	await expect(heatmap.getByLabel('Year', { exact: true })).toHaveValue('1');
	await expect(heatmap.getByRole('button', { name: /^(Previous year|Next year)$/ })).toHaveCount(0);
});

test('reading cards recover from failures and show empty and localized results', async ({ page }) => {
	await authenticate(page, 'zh');
	let calls = 0;
	await page.route('**/api/v1/stats/reading?*', (route) => {
		calls++;
		if (calls === 1) return route.abort('failed');
		const year = Number(new URL(route.request().url()).searchParams.get('year'));
		return route.fulfill({ json: stats(year, true) });
	});
	await page.goto('/stats/reading');
	await expect(page.getByRole('alert')).toHaveCount(3);
	await page.getByRole('region', { name: '阅读热力图', exact: true }).getByRole('button', { name: '重试', exact: true }).click();
	await expect(page.getByRole('alert')).toHaveCount(0);
	await expect(page.getByRole('region', { name: '阅读热力图', exact: true })).toBeVisible();
	const heatmap = page.getByRole('region', { name: '阅读热力图', exact: true });
	await expect(heatmap.getByText('每日阅读详情', { exact: true })).toHaveCount(0);
	await expect(page.getByText('此期间没有阅读记录。')).toHaveCount(2);
	expect(calls).toBe(2);
});

test('recent reading panel renders a cover gallery, time delta and focus-linked timeline', async ({ page }) => {
	await page.clock.setFixedTime(FIXED_AT);
	await authenticate(page);
	const requests: URL[] = [];
	await page.route('**/api/v1/stats/reading/recent?*', (route) => {
		const url = new URL(route.request().url());
		requests.push(url);
		return route.fulfill({ json: recentStats(recentQuery(url)) });
	});
	await page.goto('/stats/reading');
	const today = viewerToday();
	const panel = page.getByRole('region', { name: 'Recent Reading', exact: true });
	await expect(panel.getByRole('heading', { name: 'Recent Reading' })).toBeVisible();
	await expect(panel.getByRole('heading', { name: 'Recent Reading' }).locator('..')).toContainText('Mar 1 - Mar 31, 2026');
	await expect.poll(() => requests.length).toBe(1);
	expect(parameters(requests[0])).toEqual([
		['unit', 'month'], ['anchor', periodAnchor('month', today)], ['timezone', VIEWER_ZONE]
	]);
	const unitToggle = panel.getByRole('button', { name: 'Period: Month', exact: true });
	const periodSelect = panel.getByLabel('Select Period', { exact: true });
	await expect(unitToggle).toHaveAttribute('data-recent-unit', 'month');
	await expect(periodSelect.locator('option')).toHaveCount(24);
	const summary = panel.getByLabel('Recent reading summary', { exact: true });
	await expect(summary.getByText('Sessions', { exact: true }).locator('..')).toContainText('3');
	await expect(panel.getByTestId('recent-time-delta')).toContainText('+0h 30m');
	await expect(panel.getByTestId('recent-time-delta')).toContainText('↑ 50%');
	await expect(panel.getByRole('table')).toHaveCount(0);
	await expect(panel.getByRole('heading', { name: 'Current Reading', exact: true })).toHaveCount(0);
	await expect(panel.getByRole('heading', { name: 'Reading Timeline', exact: true })).toBeVisible();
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
	await panel.locator('svg rect[fill="transparent"]').last().hover();
	const tooltip = panel.getByRole('tooltip');
	await expect(tooltip).toBeVisible();
	await expect(tooltip).toContainText('1 h 30 min');
	expect(await timelineSection.boundingBox()).toEqual(sectionBox);

	await recentButton.click();
	await expect(recentButton).toHaveAttribute('aria-pressed', 'true');
	await expect(gallery.getByRole('button', { name: 'All Books', exact: true })).toHaveAttribute('aria-pressed', 'false');
	await expect(summary.getByText('Reading Time', { exact: true }).locator('..')).toContainText('1 h 0 min');
	await expect(summary.getByText('Sessions', { exact: true }).locator('..')).toContainText('2');
	await expect(panel.getByTestId('recent-time-delta')).toContainText('+0h 30m');
	await expect(panel.getByTestId('recent-time-delta')).toContainText('↑ 100%');
	await expect(panel.locator('rect[data-book-id="11"]').first()).toHaveAttribute('fill', 'var(--chart-accent)');
	await expect(panel.locator('rect[data-book-id="others"]').first()).toHaveAttribute('fill', 'var(--chart-level-1)');

	await recentButton.click();
	await expect(gallery.getByRole('button', { name: 'All Books', exact: true })).toHaveAttribute('aria-pressed', 'true');
	await expect(summary.getByText('Reading Time', { exact: true }).locator('..')).toContainText('1 h 30 min');
	await expect(panel.locator('rect[data-book-id="others"]')).toHaveCount(0);

	await unitToggle.click();
	await expect.poll(() => requests.length).toBe(2);
	expect(parameters(requests[1])).toEqual([
		['unit', 'year'], ['anchor', periodAnchor('year', today)], ['timezone', VIEWER_ZONE]
	]);
	await panel.getByRole('button', { name: 'Period: Year', exact: true }).click();
	await expect.poll(() => requests.length).toBe(3);
	expect(parameters(requests[2])).toEqual([
		['unit', 'week'], ['anchor', periodAnchor('week', today)], ['timezone', VIEWER_ZONE]
	]);
	await panel.getByRole('button', { name: 'Period: Week', exact: true }).click();
	await expect.poll(() => requests.length).toBe(4);
	expect(parameters(requests[3])).toEqual([
		['unit', 'month'], ['anchor', periodAnchor('month', today)], ['timezone', VIEWER_ZONE]
	]);
	expect(requests).toHaveLength(4);
	const accessibility = await new AxeBuilder({ page }).include('main').analyze();
	expect(accessibility.violations).toEqual([]);
});

test('recent reading panel recovers from a failed request and shows its empty state', async ({ page }) => {
	await page.clock.setFixedTime(FIXED_AT);
	await authenticate(page);
	let calls = 0;
	await page.route('**/api/v1/stats/reading/recent?*', (route) => {
		calls++;
		if (calls === 1) return route.abort('failed');
		return route.fulfill({ json: recentStats(recentQuery(new URL(route.request().url())), true) });
	});
	await page.goto('/stats/reading');
	const panel = page.getByRole('region', { name: 'Recent Reading', exact: true });
	await expect(panel.getByRole('alert')).toBeVisible();
	await panel.getByRole('button', { name: 'Try again', exact: true }).click();
	await expect(panel.getByRole('alert')).toHaveCount(0);
	await expect(panel.getByText("You haven't recorded any reading in this period.", { exact: true })).toBeVisible();
	await expect(panel.getByText('No reading in the previous period', { exact: true })).toBeVisible();
	await expect(panel.getByText('No reading activity in this period.', { exact: true })).toBeVisible();
	expect(calls).toBe(2);
});
