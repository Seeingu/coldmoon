export interface ParsedPath {
  root: string;
  dir: string;
  base: string;
  ext: string;
  name: string;
}

export interface FormatPathInput {
  root?: string;
  dir?: string;
  base?: string;
  ext?: string;
  name?: string;
}

export interface PosixPath {
  readonly sep: string;
  join(...segments: string[]): string;
  clean(p: string): string;
  dirname(p: string): string;
  basename(p: string, suffix?: string): string;
  extname(p: string): string;
  relative(from: string, to: string): string;
  isAbsolute(p: string): boolean;
}

export declare const sep: string;
export declare const delimiter: string;
export declare function join(...segments: string[]): string;
export declare function resolve(...segments: string[]): string;
export declare function clean(p: string): string;
export declare function normalize(p: string): string;
export declare function dirname(p: string): string;
export declare function basename(p: string, suffix?: string): string;
export declare function extname(p: string): string;
export declare function stem(p: string): string;
export declare function parse(p: string): ParsedPath;
export declare function format(obj: FormatPathInput): string;
export declare function relative(from: string, to: string): string;
export declare function isAbsolute(p: string): boolean;
export declare function split(p: string): [string, string];
export declare function toPosix(p: string): string;
export declare function fromPosix(p: string): string;
export declare function match(pattern: string, name: string): boolean;
export declare const posix: PosixPath;
