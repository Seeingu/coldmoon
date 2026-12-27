export interface Ok<T> {
  readonly ok: true;
  readonly value: T;
}

export interface Err<E> {
  readonly ok: false;
  readonly error: E;
}

export type Result<T, E = Error> = Ok<T> | Err<E>;

export interface Some<T> {
  readonly some: true;
  readonly value: T;
}

export interface None {
  readonly some: false;
}

export type Option<T> = Some<T> | None;

export const NONE: None = { some: false };

export function ok<T>(value: T): Ok<T> {
  return { ok: true, value };
}

export function err<E>(error: E): Err<E> {
  return { ok: false, error };
}

export function some<T>(value: T): Some<T> {
  return { some: true, value };
}

export function none(): None {
  return NONE;
}

export function isOk<T, E>(result: Result<T, E>): result is Ok<T> {
  return result.ok;
}

export function isErr<T, E>(result: Result<T, E>): result is Err<E> {
  return !result.ok;
}

export function isSome<T>(option: Option<T>): option is Some<T> {
  return option.some;
}

export function isNone<T>(option: Option<T>): option is None {
  return !option.some;
}

export function unwrap<T, E>(result: Result<T, E>): T {
  if (result.ok) {
    return result.value;
  }
  const e: unknown = result.error;
  if (e instanceof Error) {
    throw e;
  }
  throw new Error(`called unwrap() on Err: ${String(e)}`);
}

export function unwrapOr<T, E>(result: Result<T, E>, fallback: T): T {
  if (result.ok) {
    return result.value;
  }
  return fallback;
}

export function unwrapOrElse<T, E>(result: Result<T, E>, fn: (error: E) => T): T {
  if (result.ok) {
    return result.value;
  }
  return fn(result.error);
}

export function expect<T, E>(result: Result<T, E>, message: string): T {
  if (result.ok) {
    return result.value;
  }
  throw new Error(`${message}: ${String(result.error)}`);
}

export function unwrapErr<T, E>(result: Result<T, E>): E {
  if (!result.ok) {
    return result.error;
  }
  throw new Error(`called unwrapErr() on Ok: ${String(result.value)}`);
}

export function mapResult<T, U, E>(result: Result<T, E>, fn: (value: T) => U): Result<U, E> {
  if (result.ok) {
    return ok(fn(result.value));
  }
  return result;
}

export function mapErr<T, E, F>(result: Result<T, E>, fn: (error: E) => F): Result<T, F> {
  if (!result.ok) {
    return err(fn(result.error));
  }
  return result;
}

export function andThen<T, U, E>(result: Result<T, E>, fn: (value: T) => Result<U, E>): Result<U, E> {
  if (result.ok) {
    return fn(result.value);
  }
  return result;
}

export function orElse<T, E, F>(result: Result<T, E>, fn: (error: E) => Result<T, F>): Result<T, F> {
  if (result.ok) {
    return result;
  }
  return fn(result.error);
}

export function matchResult<T, E, R>(
  result: Result<T, E>,
  handlers: { ok: (value: T) => R; err: (error: E) => R },
): R {
  if (result.ok) {
    return handlers.ok(result.value);
  }
  return handlers.err(result.error);
}

export function unwrapOption<T>(option: Option<T>): T {
  if (option.some) {
    return option.value;
  }
  throw new Error("called unwrapOption() on None");
}

export function unwrapOptionOr<T>(option: Option<T>, fallback: T): T {
  if (option.some) {
    return option.value;
  }
  return fallback;
}

export function unwrapOptionOrElse<T>(option: Option<T>, fn: () => T): T {
  if (option.some) {
    return option.value;
  }
  return fn();
}

export function mapOption<T, U>(option: Option<T>, fn: (value: T) => U): Option<U> {
  if (option.some) {
    return some(fn(option.value));
  }
  return NONE;
}

export function andThenOption<T, U>(option: Option<T>, fn: (value: T) => Option<U>): Option<U> {
  if (option.some) {
    return fn(option.value);
  }
  return NONE;
}

export function matchOption<T, R>(
  option: Option<T>,
  handlers: { some: (value: T) => R; none: () => R },
): R {
  if (option.some) {
    return handlers.some(option.value);
  }
  return handlers.none();
}

export function fromNullable<T>(value: T | null | undefined): Option<T> {
  if (value === null || value === undefined) {
    return NONE;
  }
  return some(value);
}

export function toNullable<T>(option: Option<T>): T | null {
  if (option.some) {
    return option.value;
  }
  return null;
}

export function tryCatch<T>(fn: () => T): Result<T, Error> {
  try {
    return ok(fn());
  } catch (e) {
    return err(e instanceof Error ? e : new Error(String(e)));
  }
}

export async function tryCatchAsync<T>(fn: () => Promise<T>): Promise<Result<T, Error>> {
  try {
    return ok(await fn());
  } catch (e) {
    return err(e instanceof Error ? e : new Error(String(e)));
  }
}

export function collectResults<T, E>(results: Result<T, E>[]): Result<T[], E> {
  const out: T[] = [];
  for (const r of results) {
    if (!r.ok) {
      return r;
    }
    out.push(r.value);
  }
  return ok(out);
}

export function collectOptions<T>(options: Option<T>[]): Option<T[]> {
  const out: T[] = [];
  for (const o of options) {
    if (!o.some) {
      return NONE;
    }
    out.push(o.value);
  }
  return some(out);
}
