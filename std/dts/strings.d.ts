export interface CutResult {
  before: string;
  after: string;
  found: boolean;
}

export declare function lines(text: string): string[];
export declare function words(text: string): string[];
export declare function trimPrefix(text: string, prefix: string): string;
export declare function trimSuffix(text: string, suffix: string): string;
export declare function cut(text: string, sep: string): CutResult;
export declare function cutPrefix(text: string, prefix: string): string | undefined;
export declare function cutSuffix(text: string, suffix: string): string | undefined;
export declare function count(text: string, sub: string): number;
export declare function indent(text: string, prefix?: string): string;
export declare function dedent(text: string): string;
export declare function wrap(text: string, width: number): string;
export declare function truncate(text: string, maxLen: number, suffix?: string): string;
export declare function reverse(text: string): string;
export declare function camelCase(text: string): string;
export declare function snakeCase(text: string): string;
export declare function kebabCase(text: string): string;
export declare function pascalCase(text: string): string;
export declare function titleCase(text: string): string;
export declare function isBlank(text: string): boolean;
export declare function isASCII(text: string): boolean;
export declare function escapeRegExp(text: string): string;
export declare function escapeHTML(text: string): string;
export declare function unescapeHTML(text: string): string;
export declare function splitN(text: string, sep: string, n: number): string[];
