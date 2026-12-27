export type HashAlgorithm = "sha256" | "sha512" | "sha1" | "md5";

export declare function sha256(data: string | Uint8Array): string;
export declare function sha512(data: string | Uint8Array): string;
export declare function sha1(data: string | Uint8Array): string;
export declare function md5(data: string | Uint8Array): string;
export declare function hash(algorithm: HashAlgorithm, data: string | Uint8Array): string;
export declare function hashBytes(algorithm: HashAlgorithm, data: string | Uint8Array): Uint8Array;
export declare function hmacSha256(key: string | Uint8Array, data: string | Uint8Array): string;
export declare function hmacSha512(key: string | Uint8Array, data: string | Uint8Array): string;
export declare function hmacBytes(algorithm: HashAlgorithm, key: string | Uint8Array, data: string | Uint8Array): Uint8Array;
export declare function pbkdf2Sha256(password: string, salt: string | Uint8Array, iterations: number, keyLength: number): Uint8Array;
export declare function timingSafeEqual(a: string | Uint8Array, b: string | Uint8Array): boolean;
export declare function randomBytes(length: number): Uint8Array;
export declare function randomInt(min: number, max: number): number;
export declare function randomFloat(): number;
export declare function randomHex(byteLength: number): string;
export declare function randomUUID(): string;
