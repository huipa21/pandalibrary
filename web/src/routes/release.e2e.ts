import { expect, test } from '@playwright/test';
import { realAdmin, signInRealAdmin } from '../lib/real-auth.js';
import { epubFixture } from '../lib/reader/fixtures';

test.skip(!process.env.PANDA_E2E_BINARY, 'Requires the compiled server and isolated first-run setup');

async function bookFrame(page: import('@playwright/test').Page) {
	await expect
		.poll(() => page.frames().some((frame) => frame.url().startsWith('blob:')))
		.toBe(true);
	const frame = page.frames().find((candidate) => candidate.url().startsWith('blob:'));
	if (!frame) throw new Error('The imported EPUB reader frame was not created.');
	return frame;
}

test('real server setup, admin library creation, and login', async ({ page }) => {
	test.setTimeout(90_000);
	await signInRealAdmin(page);
	await expect(page.getByRole('link', { name: 'Admin Panel', exact: true })).toBeVisible();

	await page.goto('/admin/libraries');
	const form = page.getByRole('region', { name: 'New Library' });
	await form.getByLabel('Name').fill('Release Library');
	await form.getByLabel('Slug').fill('release-library');
	await form.getByRole('button', { name: 'Create library' }).click();
	await expect(page.getByText('Created “Release Library”.')).toBeVisible();

	const ids = await page.evaluate(async () => {
		const response = await fetch('/api/v1/admin/libraries?limit=50');
		if (!response.ok) throw new Error(`library request failed: ${response.status}`);
		const payload = await response.json() as { items: Array<{ id: number; name: string }> };
		return payload.items.find((item) => item.name === 'Release Library')?.id;
	});
	expect(ids).toBeDefined();
	await page.goto(`/library/${ids}`);
	await expect(page.getByRole('heading', { name: 'Release Library' })).toBeVisible();

	await page.getByRole('banner').getByRole('button', { name: 'Upload', exact: true }).click();
	const uploadDialog = page.getByRole('dialog', { name: 'Upload Books' });
	await expect(uploadDialog).toBeVisible();
	await expect(uploadDialog.locator('#bh3-library')).toBeEnabled();
	await uploadDialog.locator('#bh3-library').selectOption({ label: 'Release Library' });
	await uploadDialog.getByTestId('bh3-file-input').setInputFiles({
		name: 'Release Fixture.epub',
		mimeType: 'application/epub+zip',
		buffer: epubFixture()
	});
	await uploadDialog.getByRole('button', { name: 'Upload', exact: true }).click();
	await expect(uploadDialog.getByTestId('bh3-result')).toHaveText(/1 uploaded, 0 duplicate, 0 failed/, { timeout: 30_000 });
	await expect.poll(async () => page.evaluate(async () => {
		const response = await fetch('/api/v1/imports?limit=50');
		if (!response.ok) throw new Error(`import history request failed: ${response.status}`);
		const payload = await response.json() as {
			items: Array<{ original_name: string; book_id: number | null; status: string; error: string | null }>;
		};
		const job = payload.items.find((item) => item.original_name === 'Release Fixture.epub');
		if (!job) throw new Error('Release Fixture import job was not created.');
		if (job.status === 'failed') throw new Error(`import failed: ${job.error}`);
		return job.status;
	}), { timeout: 30_000 }).toBe('imported');
	const imported = await page.evaluate(async () => {
		const response = await fetch('/api/v1/imports?limit=50');
		const payload = await response.json() as {
			items: Array<{ original_name: string; book_id: number | null; status: string; error: string | null }>;
		};
		return payload.items.find((item) => item.original_name === 'Release Fixture.epub') ?? null;
	});
	if (!imported?.book_id) throw new Error('Release Fixture import did not produce a book.');
	const bookID = imported.book_id;

	// `/search` now defaults to the shared catalog grid; seed list mode to keep the titled result link.
	await page.addInitScript(() => localStorage.setItem('pandalibrary.view', 'list'));
	await page.goto('/search?q=Fixture%20Book');
	await expect(page.getByRole('link', { name: 'Fixture Book', exact: true })).toBeVisible();
	const fileID = await page.evaluate(async (bookID) => {
		const response = await fetch(`/api/v1/books/${bookID}`);
		if (!response.ok) throw new Error(`book request failed: ${response.status}`);
		const payload = await response.json() as {
			book: { files: Array<{ id: number }> };
		};
		return payload.book.files[0]?.id;
	}, bookID);
	expect(fileID).toBeDefined();
	await page.goto(`/read/${bookID}/${fileID}`);
	await expect(page.getByRole('heading', { name: 'Fixture Book' })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Next page' })).toBeEnabled();
	const frame = await bookFrame(page);
	await frame.evaluate(() => {
		const passage = document.querySelector('#passage');
		if (!passage) throw new Error('The imported EPUB has no expected passage.');
		const range = document.createRange();
		range.selectNodeContents(passage);
		const selection = window.getSelection();
		selection?.removeAllRanges();
		selection?.addRange(range);
		document.dispatchEvent(new Event('selectionchange'));
	});
	// One annotation: the Comment action creates the mark and its body rides on that same highlight row.
	await page.getByRole('toolbar', { name: 'Selection actions', exact: true })
		.getByRole('button', { name: 'Comment', exact: true }).click();
	await page.getByRole('textbox', { name: 'Comment', exact: true }).fill('Release validation note');
	await page.getByRole('button', { name: 'Save note' }).click();
	// Saving keeps the editor open, so close it before reading the sidebar row.
	const savedNote = page.getByRole('dialog', { name: 'Edit comment', exact: true });
	await expect(savedNote.getByRole('button', { name: 'Delete note', exact: true })).toBeVisible();
	await savedNote.getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(page.getByRole('dialog')).toHaveCount(0);
	await page.getByRole('tab', { name: 'Annotations', exact: true }).click();
	await expect(page.locator('.rp7-entry .rp7-comment')).toHaveText('Release validation note');
	await page.getByRole('button', { name: 'Next page' }).click();
	await expect.poll(async () => page.evaluate(async (bookID) => {
		const response = await fetch(`/api/v1/me/books/${bookID}`);
		if (!response.ok) throw new Error(`reading state request failed: ${response.status}`);
		const state = await response.json() as {
			highlights: Array<{ body_md: string }>;
			progress: unknown;
		};
		// One annotation: the comment body rides on its highlight row.
		return {
			highlights: state.highlights.length,
			comments: state.highlights.filter((row) => row.body_md).length,
			progress: Boolean(state.progress)
		};
	}, bookID)).toMatchObject({ highlights: 1, comments: 1, progress: true });

	await page.goto('/notes');
	const notesSearch = page.getByRole('searchbox', { name: 'Search Annotations', exact: true });
	await notesSearch.fill('Release validation note');
	await notesSearch.press('Enter');
	await expect(page.getByText('Release validation note', { exact: true })).toBeVisible();
	await expect(page.getByText('Export Notes', { exact: true })).toHaveCount(0);

	await page.goto('/shelves');
	const sidebar = page.getByRole('navigation', { name: 'Main navigation' });
	await sidebar.getByRole('button', { name: 'Collection Actions' }).click();
	await sidebar.getByRole('menuitem', { name: 'New collection' }).click();
	const creator = page.getByRole('dialog', { name: 'Create Collection' });
	await creator.getByLabel('Collection Name').fill('Release Shelf');
	await creator.getByRole('button', { name: 'Create Collection' }).click();
	await expect(page.getByRole('link', { name: 'Release Shelf' }).first()).toBeVisible();

	await page.getByRole('button', { name: 'Account Menu' }).click();
	await page.getByRole('menuitem', { name: 'Sign out' }).click();
	await expect(page).toHaveURL('/login');
	await page.getByLabel('Username').fill(realAdmin.username);
	await page.getByLabel('Password').fill(realAdmin.password);
	await page.getByRole('button', { name: 'Sign In' }).click();
	await expect(page).toHaveURL('/');
	await expect(page.getByRole('link', { name: 'Admin Panel', exact: true })).toBeVisible();
});
