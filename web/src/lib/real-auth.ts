import { expect, request as playwrightRequest, type APIRequestContext, type Page } from '@playwright/test';
import { readFile } from 'node:fs/promises';
import type { User } from './admin/types.js';

export const realAdmin = { username: 'integration-admin', password: 'integration-test-password' };

export async function signInRealAdmin(page: Page) {
	const response = await page.request.get('/api/v1/setup');
	expect(response.ok()).toBe(true);
	const { required } = await response.json() as { required: boolean };
	await page.goto(required ? '/setup' : '/login');
	if (required) {
		const tokenFile = process.env.PANDA_E2E_SETUP_TOKEN_FILE;
		if (!tokenFile) throw new Error('Real-server setup token file is not configured.');
		await page.getByLabel('One-Time Setup Token', { exact: true }).fill((await readFile(tokenFile, 'utf8')).trim());
	}
	await page.getByLabel('Username', { exact: true }).fill(realAdmin.username);
	await page.getByLabel('Password', { exact: true }).fill(realAdmin.password);
	if (required) {
		await page.getByLabel('Confirm Password', { exact: true }).fill(realAdmin.password);
	}
	await page.getByRole('button', { name: required ? 'Create administrator' : 'Sign In', exact: true }).click();
	await expect(page).toHaveURL('/');
}

/** Account fields a fixture hands to the admin API when an administrator creates it. */
export interface FixtureAccount {
	readonly username: string;
	readonly password: string;
	readonly display_name?: string;
	readonly email?: string;
	readonly role?: 'admin' | 'user';
	readonly locale?: 'en' | 'zh';
}

/** The administrator-chosen password, kept inside the server's 8-32 character rule and away from `password`. */
function temporaryPassword(password: string) {
	return password.length > 27 ? `${password.slice(0, 24)}-tmp` : `${password}-tmp`;
}

/**
 * Opens an isolated session for `username` so the administrator's cookie stays untouched,
 * signs in with `password`, and hands the session to `body`.
 */
async function withPasswordSession(
	origin: string,
	username: string,
	password: string,
	body: (session: APIRequestContext) => Promise<void>
) {
	const session = await playwrightRequest.newContext({ baseURL: origin, extraHTTPHeaders: { Origin: origin } });
	try {
		const login = await session.post('/api/v1/auth/login', { data: { username, password } });
		expect(login.ok(), await login.text()).toBe(true);
		await body(session);
		// Only a password change clears the gate, so `/auth/me` is the fixture's proof that
		// the account may use the rest of the API.
		const me = await session.get('/api/v1/auth/me');
		expect(me.ok()).toBe(true);
		const { user } = await me.json() as { user: { must_change_password: boolean } };
		expect(user.must_change_password).toBe(false);
	} finally {
		await session.dispose();
	}
}

/** Replaces the password of the session's own account through the only route the gate allows. */
async function replacePassword(session: APIRequestContext, current: string, next: string) {
	const changed = await session.post('/api/v1/me/password', {
		data: { current_password: current, new_password: next }
	});
	expect(changed.ok(), await changed.text()).toBe(true);
}

// Creates an account through the admin API and immediately completes the forced
// password reset, so the fixture behaves like a normal user. The account ends up
// with exactly the requested password. The returned payload is the creation
// response, so its `must_change_password` is the value from before the reset.
export async function createActivatedUser(request: APIRequestContext, account: FixtureAccount): Promise<{ user: User }> {
	const temporary = temporaryPassword(account.password);
	const created = await request.post('/api/v1/admin/users', { data: { ...account, password: temporary } });
	const body = await created.text();
	expect(created.status(), body).toBe(201);
	await withPasswordSession(new URL(created.url()).origin, account.username, temporary, (session) =>
		replacePassword(session, temporary, account.password)
	);
	return JSON.parse(body) as { user: User };
}

/**
 * Clears a forced password reset for an account created outside the admin API - the admin
 * UI form or an administrator password reset - and leaves it on exactly `password`, which is
 * what the caller already signs in with. The reset is applied twice: away and back.
 */
export async function activateUser(request: APIRequestContext, account: { username: string; password: string }) {
	const origin = new URL((await request.get('/api/v1/setup')).url()).origin;
	const aside = temporaryPassword(account.password);
	await withPasswordSession(origin, account.username, account.password, async (session) => {
		await replacePassword(session, account.password, aside);
		await replacePassword(session, aside, account.password);
	});
}
