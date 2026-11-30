interface Writer {
	flush(options: { keepalive: boolean; signal: AbortSignal; sync?: boolean }): Promise<void>;
}

export async function flushReaderWrites(
	progress: Writer | null,
	retired: Set<Writer>,
	sessions: Writer
): Promise<void> {
	const signal = AbortSignal.timeout(2500);
	const writers = [...retired, ...(progress ? [progress] : [])];
	await Promise.race([
		Promise.all([
			...writers.map(async (writer) => {
				// Progress is durable in IndexedDB; do not make closing wait for the push.
				await writer.flush({ keepalive: true, signal, sync: false });
				retired.delete(writer);
			}),
			sessions.flush({ keepalive: true, signal })
		]),
		new Promise<never>((_, reject) => {
			signal.addEventListener('abort', () => reject(new Error('Reader save timed out.')), { once: true });
		})
	]);
}
