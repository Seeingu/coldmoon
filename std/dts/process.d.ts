export interface ExecOptions {
  cwd?: string;
  env?: Record<string, string>;
  stdin?: string | Uint8Array;
  timeoutMs?: number;
}

export interface ExecResult {
  status: number;
  ok: boolean;
  stdout: string;
  stderr: string;
  stdoutBytes: Uint8Array;
  stderrBytes: Uint8Array;
}

export declare const argv: string[];
export declare const pid: number;
export declare const ppid: number;
export declare const platform: string;
export declare const arch: string;
export declare function cwd(): string;
export declare function which(name: string): string | null;
export declare function exec(command: string, args?: string[], options?: ExecOptions): ExecResult;
export declare function execAsync(command: string, args?: string[], options?: ExecOptions): Promise<ExecResult>;
