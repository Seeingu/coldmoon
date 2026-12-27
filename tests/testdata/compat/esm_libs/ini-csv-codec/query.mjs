export function getIn(doc, path, fallback) {
  let cur = doc;
  for (const key of path.split(".")) {
    if (cur === null || cur === undefined || typeof cur !== "object" || !Object.hasOwn(cur, key)) {
      return fallback;
    }
    cur = cur[key];
  }
  return cur;
}
