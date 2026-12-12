import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '#lib/api/client.js';
import { listSubmissions, reviewState, type Submission } from './uploads-api.js';

afterEach(() => vi.restoreAllMocks());

describe('reviewState', () => {
	it('folds internal approval states into the three admin states', () => {
		expect(reviewState('pending_review')).toBe('pending');
		expect(reviewState('approving')).toBe('approved');
		expect(reviewState('legacy')).toBe('approved');
		expect(reviewState('rejected')).toBe('rejected');
	});
});

describe('listSubmissions', () => {
	it('normalizes approval_state to review_state and drops the raw field', async () => {
		const submission = (id: number, approvalState: string): Submission & { approval_state: string } => ({
			id,
			file_name: `book-${id}.epub`,
			format: 'epub',
			size_bytes: 1024,
			title: `Book ${id}`,
			authors: [],
			language: null,
			series: null,
			has_cover: false,
			cover_url: null,
			added_by: 1,
			submitter: 'admin',
			duplicate_of_item_id: null,
			duplicate_of_title: '',
			duplicate_of_submitter: '',
			review_state: reviewState(approvalState),
			status: 'ready',
			error: null,
			created_at: '2026-01-01T00:00:00Z',
			approval_state: approvalState
		});
		const request = vi.spyOn(api, 'request').mockResolvedValue({
			items: [submission(1, 'pending_review'), submission(2, 'approving'), submission(3, 'rejected')],
			next_cursor: null
		});

		const page = await listSubmissions();

		expect(request).toHaveBeenCalledWith('/admin/uploads/submissions?limit=50', { signal: undefined });
		expect(page.items.map((item) => item.review_state)).toEqual(['pending', 'approved', 'rejected']);
		expect(page.items.every((item) => !('approval_state' in item))).toBe(true);
		expect(page.next_cursor).toBeNull();
	});
});
