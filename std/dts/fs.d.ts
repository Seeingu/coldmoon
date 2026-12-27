export interface FileStat {
  name: string;
  size: number;
  mode: number;
  mtimeMs: number;
  isDir: boolean;
  isFile: boolean;
  isSymlink: boolean;
}

export interface DirEntry {
  name: string;
  isDir: boolean;
  isFile: boolean;
  isSymlink: boolean;
}

export interface WalkEntry {
  path: string;
  relPath: string;
  name: string;
  isDir: boolean;
  isFile: boolean;
}

export declare function readText(path: string): string;
export declare function writeText(path: string, content: string): void;
export declare function appendText(path: string, content: string): void;
export declare function readBytes(path: string): Uint8Array;
export declare function writeBytes(path: string, data: Uint8Array): void;
export declare function appendBytes(path: string, data: Uint8Array): void;
export declare function readJson(path: string): unknown;
export declare function writeJson(path: string, value: unknown, indent?: string): void;
export declare function exists(path: string): boolean;
export declare function isFile(path: string): boolean;
export declare function isDir(path: string): boolean;
export declare function stat(path: string): FileStat;
export declare function lstat(path: string): FileStat;
export declare function realpath(path: string): string;
export declare function readlink(path: string): string;
export declare function symlink(target: string, linkPath: string): void;
export declare function mkdir(path: string, mode?: number): void;
export declare function mkdirAll(path: string, mode?: number): void;
export declare function remove(path: string): void;
export declare function removeAll(path: string): void;
export declare function rename(oldPath: string, newPath: string): void;
export declare function copyFile(src: string, dst: string): void;
export declare function copyDir(src: string, dst: string): void;
export declare function truncate(path: string, size: number): void;
export declare function chmod(path: string, mode: number): void;
export declare function readDir(path: string): DirEntry[];
export declare function walk(root: string): WalkEntry[];
export declare function glob(pattern: string, baseDir?: string): string[];
export declare function tempDir(): string;
export declare function makeTempDir(prefix?: string): string;
export declare function makeTempFile(prefix?: string): string;
export declare function readTextAsync(path: string): Promise<string>;
export declare function writeTextAsync(path: string, content: string): Promise<void>;
export declare function readBytesAsync(path: string): Promise<Uint8Array>;
export declare function writeBytesAsync(path: string, data: Uint8Array): Promise<void>;
export declare function statAsync(path: string): Promise<FileStat>;
export declare function readDirAsync(path: string): Promise<DirEntry[]>;
