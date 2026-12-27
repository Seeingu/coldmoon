export class Deque<T> implements Iterable<T> {
  private buf: (T | undefined)[];
  private head: number;
  private count: number;

  constructor(items?: Iterable<T>) {
    this.buf = [];
    this.head = 0;
    this.count = 0;
    if (items !== undefined) {
      for (const item of items) {
        this.pushBack(item);
      }
    }
  }

  get size(): number {
    return this.count;
  }

  get isEmpty(): boolean {
    return this.count === 0;
  }

  private ensureCapacity(needed: number): void {
    if (this.buf.length >= needed) {
      return;
    }
    const nextCap = Math.max(8, this.buf.length * 2, needed);
    const next: (T | undefined)[] = [];
    for (let i = 0; i < this.count; i++) {
      next.push(this.buf[(this.head + i) % this.buf.length]);
    }
    while (next.length < nextCap) {
      next.push(undefined);
    }
    this.buf = next;
    this.head = 0;
  }

  pushBack(value: T): void {
    this.ensureCapacity(this.count + 1);
    const idx = (this.head + this.count) % this.buf.length;
    this.buf[idx] = value;
    this.count++;
  }

  pushFront(value: T): void {
    this.ensureCapacity(this.count + 1);
    this.head = (this.head - 1 + this.buf.length) % this.buf.length;
    this.buf[this.head] = value;
    this.count++;
  }

  popBack(): T | undefined {
    if (this.count === 0) {
      return undefined;
    }
    this.count--;
    const idx = (this.head + this.count) % this.buf.length;
    const value = this.buf[idx];
    this.buf[idx] = undefined;
    return value;
  }

  popFront(): T | undefined {
    if (this.count === 0) {
      return undefined;
    }
    const value = this.buf[this.head];
    this.buf[this.head] = undefined;
    this.head = (this.head + 1) % this.buf.length;
    this.count--;
    return value;
  }

  peekFront(): T | undefined {
    if (this.count === 0) {
      return undefined;
    }
    return this.buf[this.head];
  }

  peekBack(): T | undefined {
    if (this.count === 0) {
      return undefined;
    }
    return this.buf[(this.head + this.count - 1) % this.buf.length];
  }

  at(index: number): T | undefined {
    const idx = index < 0 ? this.count + index : index;
    if (idx < 0 || idx >= this.count) {
      return undefined;
    }
    return this.buf[(this.head + idx) % this.buf.length];
  }

  clear(): void {
    this.buf = [];
    this.head = 0;
    this.count = 0;
  }

  toArray(): T[] {
    const out: T[] = [];
    for (let i = 0; i < this.count; i++) {
      out.push(this.buf[(this.head + i) % this.buf.length] as T);
    }
    return out;
  }

  *[Symbol.iterator](): Generator<T> {
    for (let i = 0; i < this.count; i++) {
      yield this.buf[(this.head + i) % this.buf.length] as T;
    }
  }
}

export class PriorityQueue<T> implements Iterable<T> {
  private heap: T[];
  private compare: (a: T, b: T) => number;

  constructor(compare?: (a: T, b: T) => number, items?: Iterable<T>) {
    this.heap = [];
    this.compare = compare ?? ((a: T, b: T): number => {
      if ((a as unknown as number) < (b as unknown as number)) {
        return -1;
      }
      if ((a as unknown as number) > (b as unknown as number)) {
        return 1;
      }
      return 0;
    });
    if (items !== undefined) {
      for (const item of items) {
        this.push(item);
      }
    }
  }

  get size(): number {
    return this.heap.length;
  }

  get isEmpty(): boolean {
    return this.heap.length === 0;
  }

  push(value: T): void {
    this.heap.push(value);
    this.siftUp(this.heap.length - 1);
  }

  pop(): T | undefined {
    const n = this.heap.length;
    if (n === 0) {
      return undefined;
    }
    const top = this.heap[0];
    const last = this.heap.pop() as T;
    if (n > 1) {
      this.heap[0] = last;
      this.siftDown(0);
    }
    return top;
  }

  peek(): T | undefined {
    if (this.heap.length === 0) {
      return undefined;
    }
    return this.heap[0];
  }

  clear(): void {
    this.heap.length = 0;
  }

  toArray(): T[] {
    return this.heap.slice().sort(this.compare);
  }

  drain(): T[] {
    const out: T[] = [];
    while (this.heap.length > 0) {
      out.push(this.pop() as T);
    }
    return out;
  }

  *[Symbol.iterator](): Generator<T> {
    const sorted = this.toArray();
    for (const item of sorted) {
      yield item;
    }
  }

  private siftUp(index: number): void {
    let i = index;
    while (i > 0) {
      const parent = Math.floor((i - 1) / 2);
      if (this.compare(this.heap[i], this.heap[parent]) < 0) {
        const tmp = this.heap[i];
        this.heap[i] = this.heap[parent];
        this.heap[parent] = tmp;
        i = parent;
      } else {
        break;
      }
    }
  }

  private siftDown(index: number): void {
    let i = index;
    const n = this.heap.length;
    while (true) {
      const left = i * 2 + 1;
      const right = i * 2 + 2;
      let smallest = i;
      if (left < n && this.compare(this.heap[left], this.heap[smallest]) < 0) {
        smallest = left;
      }
      if (right < n && this.compare(this.heap[right], this.heap[smallest]) < 0) {
        smallest = right;
      }
      if (smallest === i) {
        break;
      }
      const tmp = this.heap[i];
      this.heap[i] = this.heap[smallest];
      this.heap[smallest] = tmp;
      i = smallest;
    }
  }
}

export class LRUCache<K, V> implements Iterable<[K, V]> {
  private map: Map<K, V>;
  readonly capacity: number;

  constructor(capacity: number) {
    if (capacity < 1 || !Number.isFinite(capacity)) {
      throw new RangeError("LRUCache capacity must be a positive finite number");
    }
    this.capacity = Math.floor(capacity);
    this.map = new Map<K, V>();
  }

  get size(): number {
    return this.map.size;
  }

  get(key: K): V | undefined {
    if (!this.map.has(key)) {
      return undefined;
    }
    const val = this.map.get(key) as V;
    this.map.delete(key);
    this.map.set(key, val);
    return val;
  }

  peek(key: K): V | undefined {
    return this.map.get(key);
  }

  has(key: K): boolean {
    return this.map.has(key);
  }

  set(key: K, value: V): void {
    if (this.map.has(key)) {
      this.map.delete(key);
    } else if (this.map.size >= this.capacity) {
      const iter = this.map.keys();
      for (const oldest of iter) {
        this.map.delete(oldest);
        break;
      }
    }
    this.map.set(key, value);
  }

  delete(key: K): boolean {
    return this.map.delete(key);
  }

  clear(): void {
    this.map.clear();
  }

  keys(): K[] {
    return Array.from(this.map.keys());
  }

  values(): V[] {
    return Array.from(this.map.values());
  }

  entries(): [K, V][] {
    return Array.from(this.map.entries());
  }

  *[Symbol.iterator](): Generator<[K, V]> {
    for (const pair of this.map.entries()) {
      yield pair;
    }
  }
}

export class DefaultMap<K, V> implements Iterable<[K, V]> {
  private map: Map<K, V>;
  private factory: (key: K) => V;

  constructor(factory: (key: K) => V, entries?: Iterable<[K, V]>) {
    this.map = new Map<K, V>();
    this.factory = factory;
    if (entries !== undefined) {
      for (const [k, v] of entries) {
        this.map.set(k, v);
      }
    }
  }

  get size(): number {
    return this.map.size;
  }

  get(key: K): V {
    if (this.map.has(key)) {
      return this.map.get(key) as V;
    }
    const created = this.factory(key);
    this.map.set(key, created);
    return created;
  }

  set(key: K, value: V): this {
    this.map.set(key, value);
    return this;
  }

  has(key: K): boolean {
    return this.map.has(key);
  }

  delete(key: K): boolean {
    return this.map.delete(key);
  }

  clear(): void {
    this.map.clear();
  }

  keys(): K[] {
    return Array.from(this.map.keys());
  }

  values(): V[] {
    return Array.from(this.map.values());
  }

  entries(): [K, V][] {
    return Array.from(this.map.entries());
  }

  toMap(): Map<K, V> {
    return new Map<K, V>(this.map.entries());
  }

  *[Symbol.iterator](): Generator<[K, V]> {
    for (const pair of this.map.entries()) {
      yield pair;
    }
  }
}

export class Counter<T> implements Iterable<[T, number]> {
  private counts: Map<T, number>;

  constructor(items?: Iterable<T>) {
    this.counts = new Map<T, number>();
    if (items !== undefined) {
      for (const item of items) {
        this.add(item, 1);
      }
    }
  }

  get size(): number {
    return this.counts.size;
  }

  add(item: T, delta: number = 1): number {
    const next = (this.counts.get(item) ?? 0) + delta;
    this.counts.set(item, next);
    return next;
  }

  count(item: T): number {
    return this.counts.get(item) ?? 0;
  }

  set(item: T, value: number): void {
    this.counts.set(item, value);
  }

  delete(item: T): boolean {
    return this.counts.delete(item);
  }

  total(): number {
    let sum = 0;
    for (const v of this.counts.values()) {
      sum += v;
    }
    return sum;
  }

  mostCommon(n?: number): [T, number][] {
    const list = Array.from(this.counts.entries()).sort((a: [T, number], b: [T, number]) => b[1] - a[1]);
    if (n === undefined) {
      return list;
    }
    return list.slice(0, Math.max(0, n));
  }

  keys(): T[] {
    return Array.from(this.counts.keys());
  }

  entries(): [T, number][] {
    return Array.from(this.counts.entries());
  }

  merge(other: Counter<T>): Counter<T> {
    const out = new Counter<T>();
    for (const [k, v] of this.counts.entries()) {
      out.set(k, v);
    }
    for (const [k, v] of other.counts.entries()) {
      out.add(k, v);
    }
    return out;
  }

  *[Symbol.iterator](): Generator<[T, number]> {
    for (const pair of this.counts.entries()) {
      yield pair;
    }
  }
}

function deepEqualInner(a: unknown, b: unknown, seen: Map<object, Set<object>>): boolean {
  if (Object.is(a, b)) {
    return true;
  }
  if (typeof a !== "object" || typeof b !== "object") {
    return false;
  }
  const objA = a as object;
  const objB = b as object;
  const existing = seen.get(objA);
  if (existing !== undefined) {
    if (existing.has(objB)) {
      return true;
    }
    existing.add(objB);
  } else {
    const fresh = new Set<object>();
    fresh.add(objB);
    seen.set(objA, fresh);
  }

  if (objA instanceof Date && objB instanceof Date) {
    return Object.is(objA.getTime(), objB.getTime());
  }
  if (objA instanceof RegExp && objB instanceof RegExp) {
    return objA.source === objB.source && objA.flags === objB.flags;
  }
  if (Array.isArray(objA) && Array.isArray(objB)) {
    if (objA.length !== objB.length) {
      return false;
    }
    for (let i = 0; i < objA.length; i++) {
      if (!deepEqualInner(objA[i], objB[i], seen)) {
        return false;
      }
    }
    return true;
  }
  if (Array.isArray(objA) || Array.isArray(objB)) {
    return false;
  }
  if (objA instanceof Set && objB instanceof Set) {
    if (objA.size !== objB.size) {
      return false;
    }
    for (const x of objA) {
      if (!objB.has(x)) {
        return false;
      }
    }
    return true;
  }
  if (objA instanceof Map && objB instanceof Map) {
    if (objA.size !== objB.size) {
      return false;
    }
    for (const [k, v] of objA.entries()) {
      if (!objB.has(k) || !deepEqualInner(v, objB.get(k), seen)) {
        return false;
      }
    }
    return true;
  }
  const recA = objA as Record<string, unknown>;
  const recB = objB as Record<string, unknown>;
  const keysA = Object.keys(recA);
  const keysB = Object.keys(recB);
  if (keysA.length !== keysB.length) {
    return false;
  }
  for (const k of keysA) {
    if (!Object.hasOwn(recB, k) || !deepEqualInner(recA[k], recB[k], seen)) {
      return false;
    }
  }
  return true;
}

export function deepEqual(a: unknown, b: unknown): boolean {
  return deepEqualInner(a, b, new Map<object, Set<object>>());
}

function deepCloneInner<T>(value: T, seen: Map<object, unknown>): T {
  if (typeof value !== "object") {
    return value;
  }
  const obj = value as unknown as object;
  if (seen.has(obj)) {
    return seen.get(obj) as T;
  }
  if (obj instanceof Date) {
    return new Date(obj.getTime()) as unknown as T;
  }
  if (obj instanceof RegExp) {
    return new RegExp(obj.source, obj.flags) as unknown as T;
  }
  if (obj instanceof Uint8Array) {
    return new Uint8Array(obj) as unknown as T;
  }
  if (Array.isArray(obj)) {
    const copy: unknown[] = [];
    seen.set(obj, copy);
    for (const item of obj) {
      copy.push(deepCloneInner(item, seen));
    }
    return copy as unknown as T;
  }
  if (obj instanceof Set) {
    const copy = new Set<unknown>();
    seen.set(obj, copy);
    for (const item of obj) {
      copy.add(deepCloneInner(item, seen));
    }
    return copy as unknown as T;
  }
  if (obj instanceof Map) {
    const copy = new Map<unknown, unknown>();
    seen.set(obj, copy);
    for (const [k, v] of obj.entries()) {
      copy.set(deepCloneInner(k, seen), deepCloneInner(v, seen));
    }
    return copy as unknown as T;
  }
  const copy: Record<string, unknown> = {};
  seen.set(obj, copy);
  const rec = obj as Record<string, unknown>;
  for (const key of Object.keys(rec)) {
    copy[key] = deepCloneInner(rec[key], seen);
  }
  return copy as unknown as T;
}

export function deepClone<T>(value: T): T {
  return deepCloneInner(value, new Map<object, unknown>());
}

export function groupBy<T, K>(items: Iterable<T>, keyFn: (item: T) => K): Map<K, T[]> {
  const out = new Map<K, T[]>();
  for (const item of items) {
    const k = keyFn(item);
    const existing = out.get(k);
    if (existing !== undefined) {
      existing.push(item);
    } else {
      out.set(k, [item]);
    }
  }
  return out;
}

export function partition<T>(items: Iterable<T>, predicate: (item: T) => boolean): [T[], T[]] {
  const yes: T[] = [];
  const no: T[] = [];
  for (const item of items) {
    if (predicate(item)) {
      yes.push(item);
    } else {
      no.push(item);
    }
  }
  return [yes, no];
}

export function chunk<T>(items: T[], size: number): T[][] {
  if (size <= 0) {
    throw new RangeError("chunk size must be positive");
  }
  const step = Math.floor(size);
  const out: T[][] = [];
  for (let i = 0; i < items.length; i += step) {
    out.push(items.slice(i, i + step));
  }
  return out;
}

export function zip<A, B>(a: A[], b: B[]): [A, B][] {
  const len = Math.min(a.length, b.length);
  const out: [A, B][] = [];
  for (let i = 0; i < len; i++) {
    out.push([a[i], b[i]]);
  }
  return out;
}

export function unzip<A, B>(pairs: [A, B][]): [A[], B[]] {
  const left: A[] = [];
  const right: B[] = [];
  for (const [a, b] of pairs) {
    left.push(a);
    right.push(b);
  }
  return [left, right];
}

export function unique<T>(items: Iterable<T>): T[] {
  const seen = new Set<T>();
  const out: T[] = [];
  for (const item of items) {
    if (!seen.has(item)) {
      seen.add(item);
      out.push(item);
    }
  }
  return out;
}

export function uniqueBy<T, K>(items: Iterable<T>, keyFn: (item: T) => K): T[] {
  const seen = new Set<K>();
  const out: T[] = [];
  for (const item of items) {
    const k = keyFn(item);
    if (!seen.has(k)) {
      seen.add(k);
      out.push(item);
    }
  }
  return out;
}

export function sortBy<T>(items: Iterable<T>, keyFn: (item: T) => number | string): T[] {
  const arr: T[] = [];
  for (const item of items) {
    arr.push(item);
  }
  return arr.sort((a: T, b: T) => {
    const ka = keyFn(a);
    const kb = keyFn(b);
    if (ka < kb) {
      return -1;
    }
    if (ka > kb) {
      return 1;
    }
    return 0;
  });
}

export function countBy<T, K>(items: Iterable<T>, keyFn: (item: T) => K): Map<K, number> {
  const out = new Map<K, number>();
  for (const item of items) {
    const k = keyFn(item);
    out.set(k, (out.get(k) ?? 0) + 1);
  }
  return out;
}

export function indexBy<T, K>(items: Iterable<T>, keyFn: (item: T) => K): Map<K, T> {
  const out = new Map<K, T>();
  for (const item of items) {
    out.set(keyFn(item), item);
  }
  return out;
}

export function setUnion<T>(a: Set<T>, b: Set<T>): Set<T> {
  const out = new Set<T>(a);
  for (const x of b) {
    out.add(x);
  }
  return out;
}

export function setIntersection<T>(a: Set<T>, b: Set<T>): Set<T> {
  const out = new Set<T>();
  for (const x of a) {
    if (b.has(x)) {
      out.add(x);
    }
  }
  return out;
}

export function setDifference<T>(a: Set<T>, b: Set<T>): Set<T> {
  const out = new Set<T>();
  for (const x of a) {
    if (!b.has(x)) {
      out.add(x);
    }
  }
  return out;
}

export function setSymmetricDifference<T>(a: Set<T>, b: Set<T>): Set<T> {
  const out = new Set<T>();
  for (const x of a) {
    if (!b.has(x)) {
      out.add(x);
    }
  }
  for (const x of b) {
    if (!a.has(x)) {
      out.add(x);
    }
  }
  return out;
}

export function isSubset<T>(a: Set<T>, b: Set<T>): boolean {
  for (const x of a) {
    if (!b.has(x)) {
      return false;
    }
  }
  return true;
}

export function isSuperset<T>(a: Set<T>, b: Set<T>): boolean {
  return isSubset(b, a);
}
