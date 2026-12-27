export interface ParsedURL {
  href: string;
  protocol: string;
  username: string;
  password: string;
  host: string;
  hostname: string;
  port: string;
  origin: string;
  pathname: string;
  search: string;
  hash: string;
  query: Record<string, string>;
}

export interface URLFormatInput {
  protocol?: string;
  username?: string;
  password?: string;
  host?: string;
  hostname?: string;
  port?: string;
  pathname?: string;
  search?: string;
  hash?: string;
  query?: Record<string, string | number | boolean>;
}

export declare function parse(input: string): ParsedURL;
export declare function format(parts: URLFormatInput): string;
export declare function resolve(base: string, ref: string): string;
export declare function joinPath(base: string, ...segments: string[]): string;
export declare function parseQuery(query: string): Record<string, string[]>;
export declare function formatQuery(params: Record<string, string | number | boolean | string[]>): string;
export declare function encodeComponent(value: string): string;
export declare function decodeComponent(value: string): string;
export declare function isValid(input: string): boolean;
