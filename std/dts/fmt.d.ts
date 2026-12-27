export interface InspectOptions {
  depth?: number;
}

export declare function sprintf(format: string, ...args: unknown[]): string;
export declare function format(...args: unknown[]): string;
export declare function inspect(value: unknown, options?: InspectOptions): string;
