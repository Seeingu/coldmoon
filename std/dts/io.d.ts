export declare class Buffer {
  constructor(initial?: string | Uint8Array);
  write(data: string | Uint8Array): number;
  writeString(text: string): number;
  read(count: number): Uint8Array;
  readAll(): Uint8Array;
  bytes(): Uint8Array;
  toString(): string;
  len(): number;
  reset(): void;
}

export declare function print(...args: unknown[]): void;
export declare function println(...args: unknown[]): void;
export declare function eprint(...args: unknown[]): void;
export declare function eprintln(...args: unknown[]): void;
export declare function printf(format: string, ...args: unknown[]): void;
export declare function eprintf(format: string, ...args: unknown[]): void;
export declare function readStdinText(): string;
export declare function readStdinBytes(): Uint8Array;
export declare function readStdinLines(): string[];
export declare function readLine(): string | null;
