import { destr, safeDestr } from "./destr.mjs";

console.log("bool:", destr("true"), destr("FALSE"));
console.log("num:", destr("42"), destr("-3.5"));
console.log("nullish:", destr("null") === null, destr("undefined") === undefined);
console.log("str:", destr('"hello"'), destr("plain text"));
console.log("obj:", JSON.stringify(destr('{"a":1,"b":[2,3]}')));

const polluted = destr('{"__proto__":{"polluted":true},"ok":1}');
console.log("protoGuard:", polluted.ok, ({}).polluted === undefined);

let threw = false;
try {
  safeDestr("{bad");
} catch (e) {
  threw = true;
}
console.log("safeThrew:", threw);
