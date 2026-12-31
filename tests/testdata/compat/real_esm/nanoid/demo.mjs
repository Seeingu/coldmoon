import { nanoid, customAlphabet } from "./nanoid.mjs";

const origRandom = Math.random;
let seed = 123456789;
Math.random = () => {
  seed = (seed * 1664525 + 1013904223) >>> 0;
  return seed / 4294967296;
};

const id1 = nanoid();
const id2 = nanoid(10);
const hex = customAlphabet("0123456789abcdef", 8);
const id3 = hex();
const id4 = hex(12);
Math.random = origRandom;

console.log(id1.length, id1);
console.log(id2.length, id2);
console.log(id3.length, id3);
console.log(id4.length, id4);
