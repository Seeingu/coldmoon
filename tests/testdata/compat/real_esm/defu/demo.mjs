import { defu, createDefu } from "./defu.mjs";

const merged = defu(
  { a: 1, nested: { x: 10 }, tags: ["a"], skip: null, undef: undefined },
  { a: 2, b: 3, nested: { x: 20, y: 30 }, tags: ["b"], skip: "kept", undef: "fallback" },
);
console.log("merged:", JSON.stringify(merged));

const custom = createDefu((obj, key, value) => {
  if (typeof obj[key] === "number" && typeof value === "number") {
    obj[key] += value;
    return true;
  }
});
console.log("custom:", JSON.stringify(custom({ count: 2, name: "cm" }, { count: 5, name: "other", extra: true })));
