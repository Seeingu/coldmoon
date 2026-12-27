import { createEmitter, waitForEvent } from "./index.js";

var em = createEmitter();
var log = [];
var stop = em.on("ping", function (a, b) {
  log.push("on:" + a + ":" + b);
});
var pending = waitForEvent(em, "ping");
var n1 = em.emit("ping", 1, 2);
stop();
var n2 = em.emit("ping", 3, 4);
var waited = await pending;

console.log(n1, n2, em.count("ping"), log.join(","), waited.join(","));
