export class Iter<T> implements Iterable<T> {
  private makeGen: () => Generator<T>;

  constructor(makeGen: () => Generator<T>) {
    this.makeGen = makeGen;
  }

  *[Symbol.iterator](): Generator<T> {
    yield* this.makeGen();
  }

  map<U>(fn: (value: T, index: number) => U): Iter<U> {
    const src = this.makeGen;
    return new Iter<U>(function* () {
      let i = 0;
      for (const v of src()) {
        yield fn(v, i);
        i++;
      }
    });
  }

  filter(predicate: (value: T, index: number) => boolean): Iter<T> {
    const src = this.makeGen;
    return new Iter<T>(function* () {
      let i = 0;
      for (const v of src()) {
        if (predicate(v, i)) {
          yield v;
        }
        i++;
      }
    });
  }

  flatMap<U>(fn: (value: T, index: number) => Iterable<U>): Iter<U> {
    const src = this.makeGen;
    return new Iter<U>(function* () {
      let i = 0;
      for (const v of src()) {
        for (const inner of fn(v, i)) {
          yield inner;
        }
        i++;
      }
    });
  }

  take(n: number): Iter<T> {
    const src = this.makeGen;
    const limit = Math.max(0, Math.floor(n));
    return new Iter<T>(function* () {
      if (limit === 0) {
        return;
      }
      let taken = 0;
      for (const v of src()) {
        yield v;
        taken++;
        if (taken >= limit) {
          return;
        }
      }
    });
  }

  skip(n: number): Iter<T> {
    const src = this.makeGen;
    const toSkip = Math.max(0, Math.floor(n));
    return new Iter<T>(function* () {
      let skipped = 0;
      for (const v of src()) {
        if (skipped < toSkip) {
          skipped++;
          continue;
        }
        yield v;
      }
    });
  }

  takeWhile(predicate: (value: T, index: number) => boolean): Iter<T> {
    const src = this.makeGen;
    return new Iter<T>(function* () {
      let i = 0;
      for (const v of src()) {
        if (!predicate(v, i)) {
          return;
        }
        yield v;
        i++;
      }
    });
  }

  skipWhile(predicate: (value: T, index: number) => boolean): Iter<T> {
    const src = this.makeGen;
    return new Iter<T>(function* () {
      let skipping = true;
      let i = 0;
      for (const v of src()) {
        if (skipping && predicate(v, i)) {
          i++;
          continue;
        }
        skipping = false;
        yield v;
        i++;
      }
    });
  }

  stepBy(step: number): Iter<T> {
    if (step <= 0) {
      throw new RangeError("stepBy step must be positive");
    }
    const src = this.makeGen;
    const stride = Math.floor(step);
    return new Iter<T>(function* () {
      let i = 0;
      for (const v of src()) {
        if (i % stride === 0) {
          yield v;
        }
        i++;
      }
    });
  }

  enumerate(): Iter<[number, T]> {
    const src = this.makeGen;
    return new Iter<[number, T]>(function* () {
      let i = 0;
      for (const v of src()) {
        yield [i, v];
        i++;
      }
    });
  }

  zip<U>(other: Iterable<U>): Iter<[T, U]> {
    const src = this.makeGen;
    return new Iter<[T, U]>(function* () {
      const itA = src();
      const itB = (other as { [Symbol.iterator](): Iterator<U> })[Symbol.iterator]();
      while (true) {
        const a = itA.next();
        const b = itB.next();
        if (a.done || b.done) {
          return;
        }
        yield [a.value, b.value];
      }
    });
  }

  chain(other: Iterable<T>): Iter<T> {
    const src = this.makeGen;
    return new Iter<T>(function* () {
      for (const v of src()) {
        yield v;
      }
      for (const v of other) {
        yield v;
      }
    });
  }

  chunk(size: number): Iter<T[]> {
    if (size <= 0) {
      throw new RangeError("chunk size must be positive");
    }
    const src = this.makeGen;
    const n = Math.floor(size);
    return new Iter<T[]>(function* () {
      let batch: T[] = [];
      for (const v of src()) {
        batch.push(v);
        if (batch.length === n) {
          yield batch;
          batch = [];
        }
      }
      if (batch.length > 0) {
        yield batch;
      }
    });
  }

  window(size: number): Iter<T[]> {
    if (size <= 0) {
      throw new RangeError("window size must be positive");
    }
    const src = this.makeGen;
    const n = Math.floor(size);
    return new Iter<T[]>(function* () {
      const win: T[] = [];
      for (const v of src()) {
        win.push(v);
        if (win.length === n) {
          yield win.slice();
          win.shift();
        }
      }
    });
  }

  unique(): Iter<T> {
    const src = this.makeGen;
    return new Iter<T>(function* () {
      const seen = new Set<T>();
      for (const v of src()) {
        if (!seen.has(v)) {
          seen.add(v);
          yield v;
        }
      }
    });
  }

  inspect(fn: (value: T, index: number) => void): Iter<T> {
    const src = this.makeGen;
    return new Iter<T>(function* () {
      let i = 0;
      for (const v of src()) {
        fn(v, i);
        yield v;
        i++;
      }
    });
  }

  collect(): T[] {
    const out: T[] = [];
    for (const v of this.makeGen()) {
      out.push(v);
    }
    return out;
  }

  toSet(): Set<T> {
    const out = new Set<T>();
    for (const v of this.makeGen()) {
      out.add(v);
    }
    return out;
  }

  reduce<U>(fn: (acc: U, value: T, index: number) => U, initial: U): U {
    let acc = initial;
    let i = 0;
    for (const v of this.makeGen()) {
      acc = fn(acc, v, i);
      i++;
    }
    return acc;
  }

  fold<U>(initial: U, fn: (acc: U, value: T, index: number) => U): U {
    return this.reduce(fn, initial);
  }

  forEach(fn: (value: T, index: number) => void): void {
    let i = 0;
    for (const v of this.makeGen()) {
      fn(v, i);
      i++;
    }
  }

  find(predicate: (value: T, index: number) => boolean): T | undefined {
    let i = 0;
    for (const v of this.makeGen()) {
      if (predicate(v, i)) {
        return v;
      }
      i++;
    }
    return undefined;
  }

  any(predicate: (value: T, index: number) => boolean): boolean {
    let i = 0;
    for (const v of this.makeGen()) {
      if (predicate(v, i)) {
        return true;
      }
      i++;
    }
    return false;
  }

  all(predicate: (value: T, index: number) => boolean): boolean {
    let i = 0;
    for (const v of this.makeGen()) {
      if (!predicate(v, i)) {
        return false;
      }
      i++;
    }
    return true;
  }

  count(): number {
    let n = 0;
    for (const _v of this.makeGen()) {
      n++;
    }
    return n;
  }

  sum(): number {
    let total = 0;
    for (const v of this.makeGen()) {
      total += v as unknown as number;
    }
    return total;
  }

  first(): T | undefined {
    for (const v of this.makeGen()) {
      return v;
    }
    return undefined;
  }

  last(): T | undefined {
    let found = false;
    let current: T | undefined = undefined;
    for (const v of this.makeGen()) {
      found = true;
      current = v;
    }
    return found ? current : undefined;
  }

  nth(n: number): T | undefined {
    if (n < 0) {
      return undefined;
    }
    const target = Math.floor(n);
    let i = 0;
    for (const v of this.makeGen()) {
      if (i === target) {
        return v;
      }
      i++;
    }
    return undefined;
  }
}

export function iter<T>(source: Iterable<T>): Iter<T> {
  return new Iter<T>(function* () {
    for (const v of source) {
      yield v;
    }
  });
}

export function range(start: number, end?: number, step: number = 1): Iter<number> {
  const from = end === undefined ? 0 : start;
  const to = end === undefined ? start : end;
  if (step === 0) {
    throw new RangeError("range step must not be 0");
  }
  return new Iter<number>(function* () {
    if (step > 0) {
      for (let i = from; i < to; i += step) {
        yield i;
      }
    } else {
      for (let i = from; i > to; i += step) {
        yield i;
      }
    }
  });
}

export function repeat<T>(value: T, times?: number): Iter<T> {
  return new Iter<T>(function* () {
    if (times === undefined) {
      while (true) {
        yield value;
      }
    } else {
      const limit = Math.max(0, Math.floor(times));
      for (let i = 0; i < limit; i++) {
        yield value;
      }
    }
  });
}

export function count(start: number = 0, step: number = 1): Iter<number> {
  return new Iter<number>(function* () {
    let cur = start;
    while (true) {
      yield cur;
      cur += step;
    }
  });
}

export function cycle<T>(source: Iterable<T>): Iter<T> {
  const cache: T[] = [];
  for (const v of source) {
    cache.push(v);
  }
  return new Iter<T>(function* () {
    if (cache.length === 0) {
      return;
    }
    while (true) {
      for (const v of cache) {
        yield v;
      }
    }
  });
}

export function chain<T>(...sources: Iterable<T>[]): Iter<T> {
  return new Iter<T>(function* () {
    for (const src of sources) {
      for (const v of src) {
        yield v;
      }
    }
  });
}

export function zip<A, B>(a: Iterable<A>, b: Iterable<B>): Iter<[A, B]> {
  return iter(a).zip(b);
}

export function enumerate<T>(source: Iterable<T>): Iter<[number, T]> {
  return iter(source).enumerate();
}

export function map<T, U>(source: Iterable<T>, fn: (value: T, index: number) => U): Iter<U> {
  return iter(source).map(fn);
}

export function filter<T>(source: Iterable<T>, predicate: (value: T, index: number) => boolean): Iter<T> {
  return iter(source).filter(predicate);
}

export function flatMap<T, U>(source: Iterable<T>, fn: (value: T, index: number) => Iterable<U>): Iter<U> {
  return iter(source).flatMap(fn);
}

export function take<T>(source: Iterable<T>, n: number): Iter<T> {
  return iter(source).take(n);
}

export function skip<T>(source: Iterable<T>, n: number): Iter<T> {
  return iter(source).skip(n);
}

export function takeWhile<T>(source: Iterable<T>, predicate: (value: T, index: number) => boolean): Iter<T> {
  return iter(source).takeWhile(predicate);
}

export function skipWhile<T>(source: Iterable<T>, predicate: (value: T, index: number) => boolean): Iter<T> {
  return iter(source).skipWhile(predicate);
}

export function chunk<T>(source: Iterable<T>, size: number): Iter<T[]> {
  return iter(source).chunk(size);
}

export function window<T>(source: Iterable<T>, size: number): Iter<T[]> {
  return iter(source).window(size);
}

export function unique<T>(source: Iterable<T>): Iter<T> {
  return iter(source).unique();
}

export function reduce<T, U>(source: Iterable<T>, fn: (acc: U, value: T, index: number) => U, initial: U): U {
  return iter(source).reduce(fn, initial);
}

export function collect<T>(source: Iterable<T>): T[] {
  return iter(source).collect();
}

export function sum(source: Iterable<number>): number {
  return iter(source).sum();
}

export function any<T>(source: Iterable<T>, predicate: (value: T, index: number) => boolean): boolean {
  return iter(source).any(predicate);
}

export function all<T>(source: Iterable<T>, predicate: (value: T, index: number) => boolean): boolean {
  return iter(source).all(predicate);
}

export function find<T>(source: Iterable<T>, predicate: (value: T, index: number) => boolean): T | undefined {
  return iter(source).find(predicate);
}

export function countItems<T>(source: Iterable<T>): number {
  return iter(source).count();
}
