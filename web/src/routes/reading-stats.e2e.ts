import { expect, test, type Page } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';
import type { ReadingStats } from '#lib/stats/reading-types.js';
import type { RecentBookResponse, RecentResponse } from '#lib/stats/recent-activity-types.js';

test.use({ timezoneId: 'America/New_York' });

async function authenticate(page: Page, locale = 'en') {
	await page.route('**/api/v1/stats/reading/recent?*', (route) => {
		const days = Number(new URL(route.request().url()).searchParams.get('days'));
		return route.fulfill({ json: recentStats(days) });
	});
	await page.route('**/api/v1/libraries?*', (route) => route.fulfill({ json: { items: [], next_cursor: null } }));
	await page.route('**/api/v1/shelves?*', (route) => route.fulfill({ json: { items: [], next_cursor: null } }));
	await page.route('**/api/v1/sync/pull?*', (route) => route.fulfill({ json: {
		cursor: 0, user_books: [], reading_progress: [], highlights: [], notes: [], user_settings: []
	} }));
	await page.route('**/api/v1/setup', (route) => route.fulfill({ json: { required: false } }));
	await page.route('**/api/v1/auth/me', (route) => route.fulfill({
		json: { user: { id: 1, username: 'reader', display_name: 'Reader', role: 'user', locale } }
	}));
}

function recentStats(days: number, empty = false): RecentResponse {
	return {
		from: '2026-02-01', to: '2026-03-02', timezone: 'America/New_York', days,
		summary: {
			active_seconds: empty ? 0 : 5400, session_count: empty ? 0 : 3, books: empty ? 0 : 2,
			active_days: empty ? 0 : 2, avg_active_day_seconds: empty ? 0 : 2700,
			previous: { active_seconds: empty ? 0 : 3600, session_count: empty ? 0 : 2, books: empty ? 0 : 1, active_days: empty ? 0 : 1 },
			delta_percent: empty ? null : 50
		},
		daily: Array.from({ length: days }, (_, index) => {
			const date = new Date(Date.UTC(2026, 2, 2 - (days - 1 - index))).toISOString().slice(0, 10);
			const seconds = empty ? 0 : date === '2026-03-02' ? 5400 : 0;
			return {
				date, active_seconds: seconds, session_count: seconds ? 2 : 0,
				books: seconds ? [
					{ book_id: 11, active_seconds: 3600 }, { book_id: 12, active_seconds: 1800 }
				] : []
			};
		}),
		current: empty ? [] : [
			{ book_id: 11, title: 'Recent book', authors: ['Ada Reader'], cover_url: null, last_read: '2026-03-02', last_session_at: 1772413200000 },
			{ book_id: 12, title: 'Older book', authors: [], cover_url: null, last_read: '2026-02-20', last_session_at: 1771558800000 },
			{ book_id: 13, title: 'Never book', authors: [], cover_url: null, last_read: null, last_session_at: null }
		],
		milestones: empty ? [] : [
			{ kind: 'finished', book_id: 11, title: 'Recent book', at: 1772456400000, date: '2026-03-02', active_seconds: 42000, days: 18 },
			{ kind: 'started', book_id: 14, title: 'Plain book', at: 1772366400000, date: '2026-03-01' },
			{ kind: 'returned', book_id: 12, title: 'Older book', at: 1772280000000, date: '2026-02-28', gap_days: 24 },
			{ kind: 'progress', book_id: 11, title: 'Recent book', at: 1772193600000, date: '2026-02-27', percentage: 0.5 }
		],
		rhythm: empty ? {
			avg_session_seconds: 0, longest_session_seconds: 0, sessions_per_active_day: null,
			most_read_day: null, focus_percent: null, weekly: []
		} : {
			avg_session_seconds: 1800, longest_session_seconds: 3600, sessions_per_active_day: 1.5,
			most_read_day: { date: '2026-03-02', active_seconds: 5400 }, focus_percent: 66.7,
			weekly: [
				{ week_start: '2026-02-23', book_id: 11, active_seconds: 3600 },
				{ week_start: '2026-03-02', book_id: 12, active_seconds: 1800 }
			]
		},
		books: empty ? [] : [
			{
				book_id: 11, title: 'Recent book', authors: ['Ada Reader'], cover_url: null,
				last_read: '2026-03-02', last_session_at: 1772413200000, active_seconds: 3600,
				session_count: 2, pages_turned: 24, progress_start: 0.34, progress_end: 0.51, latest_percentage: 0.55
			},
			{
				book_id: 12, title: 'Older book', authors: [], cover_url: null,
				last_read: '2026-02-20', last_session_at: 1771558800000, active_seconds: 1800,
				session_count: 1, pages_turned: null, progress_start: null, progress_end: 0.2, latest_percentage: null
			},
			{
				book_id: 14, title: 'Plain book', authors: [], cover_url: null,
				last_read: '2026-02-19', last_session_at: 1771472400000, active_seconds: 60,
				session_count: 1, pages_turned: null, progress_start: null, progress_end: null, latest_percentage: null
			}
		]
	};
}

function bookComparison(days: number, estimate: string | null = '2026-03-12'): RecentBookResponse {
	const weekly = [
		['2026-01-05', 600], ['2026-01-12', 1200], ['2026-01-19', 0], ['2026-01-26', 900],
		['2026-02-02', 1500], ['2026-02-09', 0], ['2026-02-16', 1800], ['2026-02-23', 3600]
	] as const;
	return {
		book_id: 11, title: 'Recent book', authors: ['Ada Reader'], cover_url: null,
		from: '2026-02-01', to: '2026-03-02', timezone: 'America/New_York', days,
		active_seconds: 5400, session_count: 3, last_read: '2026-03-02',
		last_session_at: 1772413200000, latest_percentage: 0.55,
		weekly: weekly.map(([week_start, active_seconds]) => ({
			week_start, active_seconds, session_count: active_seconds > 0 ? 1 : 0
		})),
		progress: [
			{ recorded_on: '2026-02-26', percentage: 0.1 },
			{ recorded_on: '2026-02-27', percentage: 0.2 },
			{ recorded_on: '2026-02-28', percentage: 0.3 },
			{ recorded_on: '2026-03-01', percentage: 0.4 },
			{ recorded_on: '2026-03-02', percentage: 0.5 }
		],
		progress_per_hour: 8.4, estimated_completion_on: estimate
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
	const race = page.getByRole('region', { name: 'Reading Completion Race', exact: true });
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
	await expect(race.getByLabel('Year', { exact: true })).not.toHaveValue('2024');
	await weekdaysCard.getByLabel('Year', { exact: true }).selectOption('2024');
	await hoursCard.getByLabel('Year', { exact: true }).selectOption('2024');
	await race.getByLabel('Year', { exact: true }).selectOption('2024');
	await expect(race.getByText('Average Days', { exact: true }).locator('..')).toContainText('5');
	await expect(race.getByText('Median Days', { exact: true }).locator('..')).toContainText('5');
	await expect(race.getByText('Fastest Days', { exact: true }).locator('..')).toContainText('0');
	await expect(race.getByText('Slowest Days', { exact: true }).locator('..')).toContainText('10');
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
	await expect(race.getByRole('group', { name: 'Reading Progress by Book', exact: true })).toBeVisible();
	await expect(race.locator('.book-series')).toHaveCount(3);
	await expect(race.locator('.point')).toHaveCount(6);
	await expect(race.locator('.book-series').nth(1).locator('path')).toHaveAttribute('d', /H .* V /);
	for (let index = 1; index <= 3; index++) {
		await expect(race.locator('.legend').getByRole('link', { name: `Completed book ${index}`, exact: true }))
			.toHaveAttribute('href', `/books/${index}`);
	}
	await race.locator('.point').first().focus();
	await expect(race.getByRole('tooltip')).toContainText('Completed book 1');
	await expect(race.getByRole('tooltip')).toContainText('20%');
	await race.getByText('Book Completion Details', { exact: true }).first().click();
	await expect(race.getByRole('table').locator('tbody tr')).toHaveCount(3);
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
	await expect(race.getByLabel('Year', { exact: true })).toHaveValue('2024');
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
	await expect(page.getByRole('alert')).toHaveCount(4);
	await page.getByRole('region', { name: '阅读热力图', exact: true }).getByRole('button', { name: '重试', exact: true }).click();
	await expect(page.getByRole('alert')).toHaveCount(0);
	await expect(page.getByRole('region', { name: '阅读热力图', exact: true })).toBeVisible();
	const heatmap = page.getByRole('region', { name: '阅读热力图', exact: true });
	await expect(heatmap.getByText('每日阅读详情', { exact: true })).toHaveCount(0);
	await expect(page.getByText('此期间没有阅读记录。')).toHaveCount(2);
	await expect(page.getByText('此年份没有同时记录开始及完成日期的已读图书。')).toBeVisible();
	expect(calls).toBe(2);
});

test('completed books without observed progress retain details without invented chart points', async ({ page }) => {
	await authenticate(page);
	await page.route('**/api/v1/stats/reading?*', (route) => {
		const year = Number(new URL(route.request().url()).searchParams.get('year'));
		const data = stats(year);
		data.completions = data.completions.map(({ progress, first_session_on, ...completion }) => completion);
		return route.fulfill({ json: data });
	});
	await page.goto('/stats/reading');
	const race = page.getByRole('region', { name: 'Reading Completion Race', exact: true });
	await expect(race.getByText('No recorded session progress for these completed books.', { exact: true })).toBeVisible();
	await expect(race.locator('.book-series')).toHaveCount(0);
	await expect(race.getByText('Completed Books with Duration', { exact: true }).locator('..')).toContainText('3');
	await race.getByText('Book Completion Details', { exact: true }).first().click();
	await expect(race.getByRole('table').locator('tbody tr')).toHaveCount(3);
	await expect(race.getByRole('link', { name: 'Completed book 1', exact: true })).toHaveAttribute('href', '/books/1');
	await expect(race.getByRole('table').locator('tbody tr').first()).toContainText('0 days');
});


test('recent reading panel renders a summary and table, switches range and sorts locally', async ({ page }) => {
	await authenticate(page);
	const requests: URL[] = [];
	await page.route('**/api/v1/stats/reading/recent?*', (route) => {
		const url = new URL(route.request().url());
		requests.push(url);
		return route.fulfill({ json: recentStats(Number(url.searchParams.get('days'))) });
	});
	await page.goto('/stats/reading');
	const panel = page.getByRole('region', { name: 'Recent Reading', exact: true });
	await expect(panel.getByRole('heading', { name: 'Recent Reading' })).toBeVisible();
	await expect(panel.getByTestId('recent-comparison')).toContainText('↑ 50%');
	await expect(panel.getByRole('table').getByRole('link', { name: 'Recent book', exact: true })).toHaveAttribute('href', '/books/11');
	await expect(panel.getByRole('table').getByRole('link', { name: 'Recent book', exact: true })).toBeVisible();
	await expect(panel.getByRole('cell', { name: 'Today' })).toBeVisible();
	await expect(panel.getByText('34% → 51%', { exact: true })).toBeVisible();
	const recentRow = panel.getByRole('row').filter({ hasText: 'Recent book' });
	await expect(recentRow).toContainText('34% → 51%');
	await expect(recentRow).toContainText('+17%');
	const olderRow = panel.getByRole('row').filter({ hasText: 'Older book' });
	await expect(olderRow).toContainText('20%');
	await expect(olderRow).not.toContainText('→');
	const plainRow = panel.getByRole('row').filter({ hasText: 'Plain book' });
	await expect(plainRow).toContainText('—');
	await expect(panel.getByRole('region', { name: 'Active now' }).getByRole('link', { name: 'Recent book', exact: true })).toHaveAttribute('href', '/books/11');
	await expect(panel.getByRole('region', { name: 'Slowing down' }).getByRole('link', { name: 'Older book', exact: true })).toHaveAttribute('href', '/books/12');
	await expect(panel.getByRole('region', { name: 'Inactive' }).getByRole('link', { name: 'Never book', exact: true })).toHaveAttribute('href', '/books/13');
	await expect(panel.getByRole('region', { name: 'Inactive' }).getByText('Never read', { exact: true })).toBeVisible();
	const rhythm = panel.locator('details');
	await rhythm.getByText('Reading Rhythm', { exact: true }).click();
	await expect(rhythm.getByText('Average Session', { exact: true })).toBeVisible();
	await expect(rhythm.getByText('30 min', { exact: true })).toBeVisible();
	await expect(rhythm.getByText('1.5', { exact: true })).toBeVisible();
	await expect(rhythm.getByText('Mar 2, 2026 · 1 h 30 min', { exact: true })).toBeVisible();
	await expect(rhythm.getByText('67% on one book', { exact: true })).toBeVisible();
	await expect(rhythm.getByRole('img', { name: 'Time per Book per Week' })).toBeVisible();
	await rhythm.getByText('Reading Rhythm', { exact: true }).click();
	await expect(rhythm).not.toHaveAttribute('open');
	await expect(rhythm.getByText('Average Session', { exact: true })).toBeHidden();
	const milestones = panel.getByRole('region', { name: 'Milestones', exact: true });
	await expect(milestones.getByRole('link', { name: 'Finished Recent book — 11 h 40 min over 18 days', exact: true })).toHaveAttribute('href', '/books/11');
	await expect(milestones.getByRole('link', { name: 'Started Plain book', exact: true })).toHaveAttribute('href', '/books/14');
	await expect(milestones.getByRole('link', { name: 'Returned to Older book after 24 days', exact: true })).toHaveAttribute('href', '/books/12');
	await expect(milestones.getByRole('link', { name: 'Passed 50% of Recent book', exact: true })).toHaveAttribute('href', '/books/11');
	const timeline = panel.getByRole('group', { name: 'Daily reading time stacked by book' });
	await expect(timeline).toBeVisible();
	const bar = panel.getByRole('button', { name: /Mar 2, 2026.*Recent book: 1 h 0 min.*Total: 1 h 30 min/i });
	await expect(bar).toBeVisible();
	await bar.focus();
	await expect(panel.getByRole('tooltip')).toContainText('Mar 2, 2026');
	await expect(panel.getByRole('tooltip')).toContainText('Recent book 1 h 0 min');
	await panel.getByRole('button', { name: 'Recent book', exact: true }).click();
	await expect(panel.locator('rect[data-book-id="12"]')).toHaveClass(/dimmed/);
	await panel.getByRole('button', { name: 'All Books', exact: true }).click();
	await expect(panel.locator('rect[data-book-id="12"]')).not.toHaveClass(/dimmed/);
	expect([...requests[0].searchParams.keys()]).toEqual(['days', 'timezone']);
	expect(requests[0].searchParams.get('days')).toBe('30');
	expect(requests[0].searchParams.get('timezone')).toBe('America/New_York');
	await panel.getByRole('button', { name: '90 Days', exact: true }).click();
	await expect.poll(() => requests.length).toBe(2);
	expect(requests[1].searchParams.get('days')).toBe('90');
	await panel.getByRole('combobox').selectOption('time');
	await expect(panel.getByRole('row').nth(1)).toContainText('Recent book');
	await expect(panel.getByRole('row').nth(2)).toContainText('Older book');
	const accessibility = await new AxeBuilder({ page }).include('main').analyze();
	expect(accessibility.violations).toEqual([]);
});

test('recent reading panel recovers from a failed request and shows its empty state', async ({ page }) => {
	await authenticate(page);
	let calls = 0;
	await page.route('**/api/v1/stats/reading/recent?*', (route) => {
		calls++;
		if (calls === 1) return route.abort('failed');
		return route.fulfill({ json: recentStats(30, true) });
	});
	await page.goto('/stats/reading');
	const panel = page.getByRole('region', { name: 'Recent Reading', exact: true });
	await expect(panel.getByRole('alert')).toBeVisible();
	await panel.getByRole('button', { name: 'Try again', exact: true }).click();
	await expect(panel.getByRole('alert')).toHaveCount(0);
	await expect(panel.getByText("You haven't recorded any reading in this period.", { exact: true })).toBeVisible();
	await expect(panel.getByText('No reading in the previous period', { exact: true })).toBeVisible();
	await expect(panel.getByText('No reading activity in this period.', { exact: true })).toBeVisible();
	await expect(panel.getByText('Mark books as Reading to track them here.', { exact: true })).toBeVisible();
	await expect(panel.getByRole('region', { name: 'Milestones', exact: true }).getByText('No milestones in this period.', { exact: true })).toBeVisible();
	expect(calls).toBe(2);
});


test('book comparison opens from a row, closes with focus return and Back, and handles missing estimates', async ({ page }) => {
	await authenticate(page);
	let estimate: string | null = '2026-03-12';
	const requests: URL[] = [];
	await page.route('**/api/v1/stats/reading/recent/book?*', (route) => {
		const url = new URL(route.request().url());
		requests.push(url);
		return route.fulfill({ json: bookComparison(Number(url.searchParams.get('days')), estimate) });
	});
	await page.goto('/stats/reading');
	const panel = page.getByRole('region', { name: 'Recent Reading', exact: true });
	const compare = panel.getByRole('table').getByRole('button', { name: 'Compare Recent book', exact: true });
	await compare.click();
	const dialog = page.getByRole('dialog', { name: 'Recent book', exact: true });
	await expect(dialog).toBeVisible();
	await expect(dialog.getByRole('link', { name: 'Recent book', exact: true })).toHaveAttribute('href', '/books/11');
	await expect(dialog.getByText('+8.4% / hour', { exact: true })).toBeVisible();
	await expect(dialog.getByText('↑ 100%', { exact: true })).toBeVisible();
	await expect(dialog.getByRole('group', { name: 'Daily reading time stacked by book' })).toBeVisible();
	await expect(dialog.getByRole('img', { name: 'Book progress over the selected period' })).toBeVisible();
	const estimateLine = dialog.locator('p').filter({ hasText: 'Estimated Finish:' });
	await expect(estimateLine).toContainText('Mar 12, 2026');
	expect([...requests[0].searchParams.keys()]).toEqual(['book_id', 'days', 'timezone']);
	expect(requests[0].searchParams.get('book_id')).toBe('11');
	expect(requests[0].searchParams.get('days')).toBe('30');
	expect(requests[0].searchParams.get('timezone')).toBe('America/New_York');
	const close = dialog.getByRole('button', { name: 'Close book comparison', exact: true }).last();
	await expect(close).toBeFocused();
	await close.click();
	await expect(dialog).toHaveCount(0);
	await expect(compare).toBeFocused();

	await compare.click();
	await expect(dialog).toBeVisible();
	await page.goBack();
	await expect(dialog).toHaveCount(0);
	await expect(compare).toBeFocused();

	estimate = null;
	await compare.click();
	await expect(dialog).toBeVisible();
	await expect(dialog.getByText('Estimated Finish:', { exact: true })).toHaveCount(0);
	await expect(dialog.getByText('Estimated completion from a linear trend over your progress samples.')).toHaveCount(0);
	await dialog.getByRole('button', { name: 'Close book comparison', exact: true }).last().click();
	await expect(dialog).toHaveCount(0);
});
