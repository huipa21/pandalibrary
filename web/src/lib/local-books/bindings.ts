import { BINDINGS_STORE, openLocalBooksDatabase, requestResult, transactionDone } from './idb.js';

export interface LocalBookBinding {
	readonly user_id: number;
	readonly sha256: string;
	readonly book_id: number;
	readonly book_file_id: number;
	readonly filename: string;
	readonly format: string;
	readonly last_opened_at: number;
}

export async function saveLocalBinding(binding: LocalBookBinding): Promise<void> {
	if (!Number.isSafeInteger(binding.user_id) || binding.user_id < 1 ||
		!/^[a-f0-9]{64}$/.test(binding.sha256) ||
		!Number.isSafeInteger(binding.book_id) || binding.book_id < 1 ||
		!Number.isSafeInteger(binding.book_file_id) || binding.book_file_id < 1) {
		throw new Error('The local book binding is invalid.');
	}
	const database = await openLocalBooksDatabase();
	const transaction = database.transaction(BINDINGS_STORE, 'readwrite');
	const done = transactionDone(transaction);
	transaction.objectStore(BINDINGS_STORE).put(binding);
	await done;
}

export async function getLocalBinding(userId: number, sha256: string): Promise<LocalBookBinding | null> {
	const database = await openLocalBooksDatabase();
	const transaction = database.transaction(BINDINGS_STORE, 'readonly');
	const result = await requestResult(transaction.objectStore(BINDINGS_STORE).get([userId, sha256]) as IDBRequest<LocalBookBinding | undefined>);
	return result ?? null;
}

export async function listLocalBindings(userId: number): Promise<LocalBookBinding[]> {
	const database = await openLocalBooksDatabase();
	const transaction = database.transaction(BINDINGS_STORE, 'readonly');
	const all = await requestResult(transaction.objectStore(BINDINGS_STORE).getAll() as IDBRequest<LocalBookBinding[]>);
	return all.filter((binding) => binding.user_id === userId).sort((a, b) => b.last_opened_at - a.last_opened_at);
}

export async function deleteLocalBinding(userId: number, sha256: string): Promise<void> {
	const database = await openLocalBooksDatabase();
	const transaction = database.transaction(BINDINGS_STORE, 'readwrite');
	const done = transactionDone(transaction);
	transaction.objectStore(BINDINGS_STORE).delete([userId, sha256]);
	await done;
}
