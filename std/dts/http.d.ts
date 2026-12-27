export interface HttpRequestOptions {
  method?: string;
  headers?: Record<string, string>;
  body?: string | Uint8Array;
  json?: unknown;
  timeoutMs?: number;
}

export interface HttpResponse {
  status: number;
  statusText: string;
  ok: boolean;
  url: string;
  headers: Record<string, string>;
  bodyBytes: Uint8Array;
  text(): string;
  json(): unknown;
  header(name: string): string | undefined;
}

export interface HttpServerRequest {
  method: string;
  url: string;
  path: string;
  headers: Record<string, string>;
  query: Record<string, string>;
  body: string;
  bodyBytes: Uint8Array;
  text(): string;
  json(): unknown;
}

export interface HttpServerResponse {
  status?: number;
  headers?: Record<string, string>;
  body?: string | Uint8Array;
  json?: unknown;
}

export interface HttpServeOptions {
  host?: string;
  port?: number;
}

export interface HttpServer {
  readonly addr: string;
  readonly host: string;
  readonly port: number;
  readonly url: string;
  close(): void;
}

export interface HttpStatusCodes {
  readonly OK: number;
  readonly CREATED: number;
  readonly ACCEPTED: number;
  readonly NO_CONTENT: number;
  readonly MOVED_PERMANENTLY: number;
  readonly FOUND: number;
  readonly NOT_MODIFIED: number;
  readonly BAD_REQUEST: number;
  readonly UNAUTHORIZED: number;
  readonly FORBIDDEN: number;
  readonly NOT_FOUND: number;
  readonly METHOD_NOT_ALLOWED: number;
  readonly CONFLICT: number;
  readonly INTERNAL_SERVER_ERROR: number;
  readonly NOT_IMPLEMENTED: number;
  readonly BAD_GATEWAY: number;
  readonly SERVICE_UNAVAILABLE: number;
}

export declare const STATUS: HttpStatusCodes;
export declare function statusText(code: number): string;
export declare function request(url: string, options?: HttpRequestOptions): Promise<HttpResponse>;
export declare function get(url: string, options?: HttpRequestOptions): Promise<HttpResponse>;
export declare function post(url: string, body?: string | Uint8Array | unknown, options?: HttpRequestOptions): Promise<HttpResponse>;
export declare function put(url: string, body?: string | Uint8Array | unknown, options?: HttpRequestOptions): Promise<HttpResponse>;
export declare function patch(url: string, body?: string | Uint8Array | unknown, options?: HttpRequestOptions): Promise<HttpResponse>;
export declare function del(url: string, options?: HttpRequestOptions): Promise<HttpResponse>;
export declare function head(url: string, options?: HttpRequestOptions): Promise<HttpResponse>;
export declare function serve(
  options: HttpServeOptions,
  handler: (req: HttpServerRequest) => HttpServerResponse | string | Uint8Array | Promise<HttpServerResponse | string | Uint8Array>,
): HttpServer;
