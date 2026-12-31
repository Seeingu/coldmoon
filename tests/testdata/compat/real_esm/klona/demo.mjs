import { klona } from "./klona.mjs";

const input = {
  n: 42,
  s: "coldmoon",
  nil: null,
  arr: [1, { b: [2, 3] }],
  d: new Date(Date.UTC(2026, 0, 2, 3, 4, 5)),
  re: /abc\d+/gi,
  m: new Map([["k", { v: 7 }]]),
  st: new Set([1, 2, 3]),
  u8: new Uint8Array([10, 20, 30]),
};
const copy = klona(input);
copy.arr[1].b.push(99);
copy.m.get("k").v = 999;
copy.st.add(4);
copy.u8[0] = 77;

console.log("sameRef:", copy === input, copy.arr === input.arr, copy.m === input.m);
console.log("orig:", input.arr[1].b.join(","), input.m.get("k").v, input.st.size, input.u8[0]);
console.log("copy:", copy.arr[1].b.join(","), copy.m.get("k").v, copy.st.size, copy.u8[0]);
console.log("date:", copy.d.toISOString(), copy.d !== input.d);
console.log("re:", copy.re.source, copy.re.flags, copy.re !== input.re);
console.log("nil:", copy.nil === null);
