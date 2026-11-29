import { expect, test } from '@playwright/test';

const user = {
	id: 1,
	username: 'admin',
	display_name: 'Library Admin',
	role: 'admin',
	locale: 'en'
};

test('setup, manage an app password, sign out, and sign in', async ({ page }) => {
	await page.route('**/api/v1/sync/pull?*', (route) => route.fulfill({ json: {
		cursor: 0, user_books: [], reading_progress: [], highlights: [], notes: [], user_settings: []
	} }));
	await page.route('**/api/v1/me/settings*', (route) => route.fulfill({ json: { settings: [] } }));
	await page.route('**/api/v1/libraries**', (route) => route.fulfill({ json: { items: [], next_cursor: null } }));
	await page.route('**/api/v1/shelves**', (route) => route.fulfill({ json: { items: [], next_cursor: null } }));
	await page.route('**/api/v1/me/book-states**', (route) => route.fulfill({ json: { items: [] } }));
	await page.route('**/api/v1/wordbooks*', (route) => route.fulfill({ json: { items: [], next_cursor: null } }));
	let setupRequired = true;
	let authenticated = false;
	let passwords: Array<{ id: number; kind: string; label: string; created_at: string }> = [];
	let nextPasswordID = 1;

	await page.route('**/api/v1/setup', async (route) => {
		if (route.request().method() === 'POST') {
			setupRequired = false;
			authenticated = true;
			await route.fulfill({ json: { user } });
			return;
		}
		await route.fulfill({ json: { required: setupRequired } });
	});
	await page.route('**/api/v1/auth/me', async (route) => {
		if (authenticated) {
			await route.fulfill({ json: { user } });
			return;
		}
		await route.fulfill({
			status: 401,
			contentType: 'application/problem+json',
			body: JSON.stringify({ title: 'Unauthorized', status: 401 })
		});
	});
	await page.route('**/api/v1/auth/login', async (route) => {
		authenticated = true;
		await route.fulfill({ json: { user } });
	});
	await page.route('**/api/v1/auth/logout', async (route) => {
		authenticated = false;
		await route.fulfill({ json: { logged_out: true } });
	});
	await page.route('**/api/v1/me/profile**', async (route) => {
		if (route.request().method() === 'PATCH') {
			await route.fulfill({ json: { user } });
			return;
		}
		await route.fulfill({ json: { user } });
	});
	await page.route('**/api/v1/me/app-passwords', async (route) => {
		if (route.request().method() === 'POST') {
			const body = route.request().postDataJSON() as { kind: string; label: string };
			const created = {
				id: nextPasswordID++,
				kind: body.kind,
				label: body.label,
				created_at: new Date().toISOString(),
				secret: 'ABCD-EFGH-JKLM-NPQR'
			};
			passwords = [...passwords, created];
			await route.fulfill({ json: { app_password: created } });
			return;
		}
		await route.fulfill({ json: { app_passwords: passwords } });
	});
	await page.route('**/api/v1/me/app-passwords/*', async (route) => {
		const id = Number(route.request().url().split('/').at(-1));
		passwords = passwords.filter((password) => password.id !== id);
		await route.fulfill({ json: { revoked: true } });
	});

	await page.goto('/setup');
	await page.getByLabel('One-Time Setup Token').fill('setup-token');
	await page.getByLabel('Username').fill('admin');
	const passwordInput = page.getByLabel('Password', { exact: true });
	await passwordInput.fill('correct horse battery');
	await page.getByRole('button', { name: 'Show password' }).first().click();
	await expect(passwordInput).toHaveAttribute('type', 'text');
	await page.getByRole('button', { name: 'Hide password' }).first().click();
	await expect(passwordInput).toHaveAttribute('type', 'password');
	const confirmationInput = page.getByLabel('Confirm Password', { exact: true });
	await confirmationInput.fill('different password');
	await page.getByRole('button', { name: 'Create administrator' }).click();
	await expect(page.getByText('The passwords do not match.')).toBeVisible();
	await confirmationInput.fill('correct horse battery');
	await page.getByRole('button', { name: 'Create administrator' }).click();
	await expect(page).toHaveURL('/');
	await page.getByRole('button', { name: 'Account Menu' }).click();
	await expect(page.getByRole('menuitem', { name: 'Settings' })).toBeVisible();

	await page.getByRole('menuitem', { name: 'Settings' }).click();
	const settings = page.getByRole('dialog', { name: 'Settings' });
	await settings.getByRole('tab', { name: 'App Passwords' }).click();
	await page.getByLabel('Service').selectOption('kosync');
	await page.getByLabel('Device Label').fill('E-reader');
	await page.getByRole('button', { name: 'Create password' }).click();
	await expect(page.getByText('ABCD-EFGH-JKLM-NPQR')).toBeVisible();
	await page.getByRole('button', { name: 'Revoke' }).click();
	await expect(page.getByText('E-reader')).toHaveCount(0);
	await page.keyboard.press('Escape');
	await expect(page.getByRole('dialog', { name: 'Settings' })).toHaveCount(0);

	await page.getByRole('button', { name: 'Account Menu' }).click();
	await page.getByRole('menuitem', { name: 'Sign out' }).click();
	await expect(page).toHaveURL('/login');
	await page.getByLabel('Username').fill('admin');
	await page.getByLabel('Password').fill('correct horse battery');
	await page.getByRole('button', { name: 'Sign In' }).click();
	await expect(page).toHaveURL('/');
	await expect(page.getByRole('button', { name: 'Account Menu' })).toBeVisible();
});
