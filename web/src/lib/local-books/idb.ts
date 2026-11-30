export const LOCAL_BOOKS_DATABASE = 'pandalibrary-local-books';
export const LOCAL_BOOKS_VERSION = 1;
export const BINDINGS_STORE = 'bindings';
export const QUEUE_STORE = 'queue';

let opening: Promise<IDBDatabase> | null = null;
let openingFactory: IDBFactory | null = null;

export function localBooksAvailable(): boolean {
	return typeof indexedDB !== 'undefined';
}

export function openLocalBooksDatabase(): Promise<IDBDatabase> {
	if (!localBooksAvailable()) return Promise.reject(new Error('IndexedDB is unavailable.'));
	// Browsers keep one stable factory. Tests can replace the global between cases;
	// close the stale connection instead of writing into the previous fake database.
	if (opening && openingFactory !== indexedDB) {
		void opening.then((database) => database.close()).catch(() => {});
		opening = null;
		openingFactory = null;
	}
	if (opening) return opening;
	openingFactory = indexedDB;
	opening = new Promise((resolve, reject) => {
		const request = indexedDB.open(LOCAL_BOOKS_DATABASE, LOCAL_BOOKS_VERSION);
		request.onupgradeneeded = () => {
			const database = request.result;
			if (!database.objectStoreNames.contains(BINDINGS_STORE)) {
				database.createObjectStore(BINDINGS_STORE, { keyPath: ['user_id', 'sha256'] });
			}
			if (!database.objectStoreNames.contains(QUEUE_STORE)) {
				database.createObjectStore(QUEUE_STORE, { keyPath: 'id', autoIncrement: true });
			}
		};
		request.onsuccess = () => {
			const database = request.result;
			database.onversionchange = () => {
				database.close();
				opening = null;
			};
			resolve(database);
		};
		request.onerror = () => {
			opening = null;
			openingFactory = null;
			reject(request.error ?? new Error('Could not open local book storage.'));
		};
		request.onblocked = () => {
			opening = null;
			openingFactory = null;
			reject(new Error('Local book storage is blocked by another tab.'));
		};
	});
	return opening;
}

export function resetLocalBooksDatabaseForTests(): void {
	if (!opening) return;
	void opening.then((database) => database.close()).catch(() => {});
	opening = null;
	openingFactory = null;
}

export function requestResult<T>(request: IDBRequest<T>): Promise<T> {
	return new Promise((resolve, reject) => {
		request.onsuccess = () => resolve(request.result);
		request.onerror = () => reject(request.error ?? new Error('Local book storage request failed.'));
	});
}

export function transactionDone(transaction: IDBTransaction): Promise<void> {
	return new Promise((resolve, reject) => {
		transaction.oncomplete = () => resolve();
		transaction.onerror = () => reject(transaction.error ?? new Error('Local book storage transaction failed.'));
		transaction.onabort = () => reject(transaction.error ?? new Error('Local book storage transaction aborted.'));
	});
}
