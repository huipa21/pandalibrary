import { expect, test, type APIRequestContext } from '@playwright/test';
import { randomUUID } from 'node:crypto';
import type { Book } from '../lib/catalog/types.js';
import { epubFixture, pdfFixture } from '../lib/reader/fixtures.js';
import { signInRealAdmin } from '../lib/real-auth.js';

test.skip(!process.env.PANDA_E2E_BINARY, 'Requires the compiled real server');
test.use({ serviceWorkers: 'block' });

async function checked(response: Awaited<ReturnType<APIRequestContext['get']>>, status = 200) {
	expect(response.status(), await response.text()).toBe(status);
	return response;
}

async function getBook(api: APIRequestContext, id: number): Promise<Book> {
	return (await (await checked(await api.get(`/api/v1/books/${id}`))).json() as { book: Book }).book;
}

test('admins review and verify attachments in Files and choose the default file', async ({ page }) => {
	test.setTimeout(120_000);
	await signInRealAdmin(page);
	const suffix = randomUUID().slice(0, 8);
	const created = await checked(await page.request.post('/api/v1/admin/libraries', {
		data: { name: `Files ${suffix}`, slug: `files-${suffix}` }
	}), 201);
	const { library } = await created.json() as { library: { id: number } };
	const uploaded = await checked(await page.request.post('/api/v1/uploads', {
		multipart: {
			library_id: String(library.id),
			file: { name: `Files ${suffix}.pdf`, mimeType: 'application/pdf', buffer: Buffer.concat([pdfFixture(), Buffer.from(`%${suffix}\n`)]) }
		}
	}), 202);
	const { job } = await uploaded.json() as { job: { id: number } };
	let bookID = 0;
	await expect.poll(async () => {
		const { items } = await (await checked(await page.request.get('/api/v1/imports?limit=100'))).json() as {
			items: Array<{ id: number; status: string; book_id: number | null }>;
		};
		const item = items.find((entry) => entry.id === job.id);
		bookID = item?.book_id ?? 0;
		return item?.status;
	}, { timeout: 30_000 }).toBe('imported');

	await page.goto(`/books/${bookID}`);
	await expect(page.getByRole('button', { name: 'Add File', exact: true })).toHaveCount(0);
	await page.getByRole('navigation', { name: 'Book sections' }).getByRole('link', { name: 'Files', exact: true }).click();
	await page.getByRole('button', { name: 'Add File', exact: true }).click();
	const dialog = page.getByRole('dialog', { name: 'Add File', exact: true });
	await expect(dialog.getByRole('button', { name: 'Upload', exact: true })).toBeDisabled();
	const chooser = page.waitForEvent('filechooser');
	await dialog.getByRole('button', { name: 'Select files', exact: true }).click();
	await (await chooser).setFiles({
		name: `Files ${suffix} second edition.epub`, mimeType: 'application/epub+zip',
		buffer: epubFixture(`Files ${suffix} 2nd`)
	});
	await expect(dialog.getByText(`Files ${suffix} second edition.epub`, { exact: true })).toBeVisible();
	expect((await getBook(page.request, bookID)).files).toHaveLength(1);
	await dialog.getByRole('button', { name: 'Upload', exact: true }).click();
	await expect(page.getByText('Added 1 file(s) to this book.')).toBeVisible({ timeout: 30_000 });
	await dialog.getByTestId('dialog-close').click();
	await expect(page.getByRole('button', { name: `Select Files ${suffix} second edition.epub`, exact: true })).toBeVisible();
	const attached = await getBook(page.request, bookID);
	expect(attached.files.map((file) => file.format).sort()).toEqual(['epub', 'pdf']);
	expect(attached.files.every((file) => !file.is_default)).toBe(true);

	await page.getByRole('button', { name: 'Add File', exact: true }).click();
	await dialog.getByTestId('add-file-input').setInputFiles({
		name: `Files ${suffix} repeated.epub`, mimeType: 'application/epub+zip',
		buffer: epubFixture(`Files ${suffix} 2nd`)
	});
	await dialog.getByRole('button', { name: 'Upload', exact: true }).click();
	await expect(dialog.getByRole('alert')).toContainText('already attached to this book', { timeout: 30_000 });
	await dialog.getByRole('button', { name: `Remove Files ${suffix} repeated.epub`, exact: true }).click();
	await dialog.getByTestId('add-file-input').setInputFiles({
		name: 'damaged.epub', mimeType: 'application/epub+zip', buffer: Buffer.from('not an EPUB')
	});
	await dialog.getByRole('button', { name: 'Upload', exact: true }).click();
	await expect(dialog.getByRole('alert')).toContainText('Could not add damaged.epub', { timeout: 30_000 });
	expect((await getBook(page.request, bookID)).files).toHaveLength(2);
	await dialog.getByTestId('dialog-close').click();

	const pdf = attached.files.find((file) => file.format === 'pdf')!;
	await page.goto(`/books/${bookID}/files`);
	await page.getByRole('button', { name: `Select ${pdf.original_filename}` }).click();
	const pdfRow = page.getByRole('button', { name: `Select ${pdf.original_filename}` }).locator('..');
	await page.getByRole('button', { name: `Actions for ${pdf.original_filename}` }).click();
	await page.getByRole('menuitem', { name: 'Set as default', exact: true }).click();
	await expect(pdfRow.getByRole('img', { name: 'Default' })).toBeVisible();
	expect((await getBook(page.request, bookID)).files.find((file) => file.is_default)?.id).toBe(pdf.id);

	await page.getByRole('button', { name: `Actions for ${pdf.original_filename}` }).click();
	await page.getByRole('menuitem', { name: 'Clear default', exact: true }).click();
	await expect(pdfRow.getByRole('img', { name: 'Default' })).toHaveCount(0);
	expect((await getBook(page.request, bookID)).files.some((file) => file.is_default)).toBe(false);
	await page.goto(`/books/${bookID}`);
	await expect(page.getByRole('region', { name: 'Editions', exact: true })).toHaveCount(0);
	await expect(page.getByText('Files on disk: 2', { exact: true })).toHaveCount(0);

	const privateShelfResponse = await checked(await page.request.get('/api/v1/me/private-shelf'));
	const { library: personalLibrary } = await privateShelfResponse.json() as {
		library: { id: number; name: string };
	};
	const collectionResponse = await checked(await page.request.post('/api/v1/shelves', {
		data: { kind: 'private', name: `Files collection ${suffix}`, description: null }
	}), 201);
	const { shelf } = await collectionResponse.json() as { shelf: { id: number } };
	await checked(await page.request.put(`/api/v1/shelves/${shelf.id}/books/${bookID}`, { data: {} }));
	await page.goto(`/books/${bookID}/files`);
	await page.getByRole('button', { name: 'Copy to Private Library', exact: true }).click();
	const copyDialog = page.getByRole('dialog', { name: 'Copy to Private Library' });
	await expect(copyDialog.getByRole('combobox')).toHaveCount(0);
	await copyDialog.getByRole('button', { name: 'Copy to Private Library', exact: true }).click();
	await expect(page.getByText('Copied “' + attached.title + '” to your Private Library.', { exact: true })).toBeVisible();
	const shaOf = (file: { download_url: string }) =>
		new URL(file.download_url, 'http://localhost').searchParams.get('v');
	// The public source keeps its library and files.
	const source = await getBook(page.request, bookID);
	expect(source.library_id).not.toBe(personalLibrary.id);
	expect(source.files.map(shaOf).sort()).toEqual(attached.files.map(shaOf).sort());
	// The copy lives on the private shelf and reuses the same content blobs.
	await page.getByRole('button', { name: 'Open Copy', exact: true }).click();
	await expect(page).toHaveURL(/\/books\/\d+$/);
	const copyID = Number(new URL(page.url()).pathname.split('/').pop());
	expect(copyID).not.toBe(bookID);
	const copy = await getBook(page.request, copyID);
	expect(copy.library_id).toBe(personalLibrary.id);
	expect(copy.files.map(shaOf).sort()).toEqual(attached.files.map(shaOf).sort());
	await page.goto(`/books/${bookID}/files`);
	await expect(page.getByRole('region', { name: 'Library', exact: true })).not.toContainText(personalLibrary.name);
	await expect(page.getByRole('list', { name: 'Collections', exact: true })).toContainText(`Files collection ${suffix}`);
});
