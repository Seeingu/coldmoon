import { createRouter } from "./index.mjs";

const router = createRouter();
router.use(async (ctx, next) => {
  ctx.headers.push("mw1");
  const res = await next();
  return { ...res, trace: ctx.headers.join(">") };
});
router.add("GET", "/users/:id", async (ctx) => ({
  status: 200,
  body: `user:${ctx.params.id}`,
}));
router.add("GET", "/files/*", async (ctx) => ({
  status: 200,
  body: `file:${ctx.params.wildcard}`,
}));

const r1 = await router.dispatch({ method: "GET", path: "/users/42" });
const r2 = await router.dispatch({ method: "GET", path: "/files/a/b.txt" });
const r3 = await router.dispatch({ method: "POST", path: "/missing" });
console.log(r1.status, r1.body, r1.trace);
console.log(r2.status, r2.body, r2.trace);
console.log(r3.status, r3.body);
