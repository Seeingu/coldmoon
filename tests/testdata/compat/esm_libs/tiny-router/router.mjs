import { compilePattern } from "./matcher.mjs";

export function createRouter() {
  const routes = new Map();
  const middlewares = [];

  function use(fn) {
    middlewares.push(fn);
  }

  function add(method, pattern, handler) {
    const key = method.toUpperCase();
    if (!routes.has(key)) {
      routes.set(key, []);
    }
    routes.get(key).push({ matcher: compilePattern(pattern), handler });
  }

  async function dispatch(req) {
    const list = routes.get(req.method.toUpperCase()) ?? [];
    for (const entry of list) {
      const params = entry.matcher.match(req.path);
      if (params !== null) {
        const ctx = { ...req, params, headers: [] };
        const run = async (index) => {
          if (index < middlewares.length) {
            return middlewares[index](ctx, () => run(index + 1));
          }
          return entry.handler(ctx);
        };
        return run(0);
      }
    }
    return { status: 404, body: "not-found" };
  }

  return { use, add, dispatch };
}
