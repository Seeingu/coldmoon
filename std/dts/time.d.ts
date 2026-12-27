export interface Stopwatch {
  elapsedMs(): number;
  elapsed(): string;
  reset(): void;
}

export interface TimeComponents {
  year: number;
  month: number;
  day: number;
  hour: number;
  minute: number;
  second: number;
  millisecond: number;
  weekday: number;
  yearDay: number;
}

export declare const MILLISECOND: number;
export declare const SECOND: number;
export declare const MINUTE: number;
export declare const HOUR: number;
export declare const DAY: number;

export declare function now(): number;
export declare function nowUnix(): number;
export declare function nowNanos(): bigint;
export declare function monotonic(): number;
export declare function stopwatch(): Stopwatch;
export declare function sleep(ms: number): Promise<void>;
export declare function timeout<T>(promise: Promise<T>, ms: number, message?: string): Promise<T>;
export declare function parseDuration(duration: string): number;
export declare function formatDuration(ms: number): string;
export declare function formatISO(ms?: number): string;
export declare function parseISO(iso: string): number;
export declare function format(ms: number, pattern: string, utc?: boolean): string;
export declare function components(ms?: number, utc?: boolean): TimeComponents;
