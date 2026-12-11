import { deleteAnnotation } from './annotations.js';
import { saveMutation } from '#lib/sync/client.js';

/**
 * Deletes every given highlight row through the offline outbox, in order. A queued write is still
 * a success, and the first rejection stops the batch so the caller can restore what it dropped.
 */
export async function deleteAnnotationRows(ids: Iterable<string>): Promise<void> {
	for (const id of ids) await saveMutation(deleteAnnotation(id));
}
