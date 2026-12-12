import type { StatsDay } from './types.js';

export interface HeatmapStats {
	year: number;
	timezone: string;
	daily: StatsDay[];
	books: { read: number; read_and_reading: number };
}
