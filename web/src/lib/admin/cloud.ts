/** One cloud backup target slot and its upload queue counts. */
export interface CloudTargetStatus {
	target: string;
	configured: boolean;
	enabled: boolean;
	done: number;
	pending: number;
	uploading: number;
	failed: number;
	unsupported: number;
	bytes: number;
}

/** Tier windows reported for the administration view. */
export interface CloudPolicy {
	tier_enabled: boolean;
	hot_days: number;
	evict_days: number;
	cache_bytes: number;
}

export interface CloudStatus {
	enabled: boolean;
	targets?: CloudTargetStatus[];
	policy?: CloudPolicy;
	retain?: number;
	configured?: string[];
}
