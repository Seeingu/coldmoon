import mitt from "./mitt.mjs";

const emitter = mitt();
const log = [];
const onFoo = (e) => log.push("foo:" + e.a);
emitter.on("foo", onFoo);
emitter.on("*", (type, e) => log.push("*:" + type + ":" + (e?.a ?? e)));
emitter.emit("foo", { a: 1 });
emitter.off("foo", onFoo);
emitter.emit("foo", { a: 2 });
emitter.emit("bar", "hi");

console.log(log.join("|"));
console.log("fooCount:", emitter.all.get("foo").length, "starCount:", emitter.all.get("*").length);
