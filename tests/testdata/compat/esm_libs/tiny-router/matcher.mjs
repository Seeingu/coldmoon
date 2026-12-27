export function compilePattern(pattern) {
  const parts = pattern.split("/").filter((s) => s.length > 0);
  return {
    raw: pattern,
    parts,
    match(pathname) {
      const actual = pathname.split("/").filter((s) => s.length > 0);
      const params = {};
      for (let i = 0; i < parts.length; i++) {
        const seg = parts[i];
        if (seg === "*") {
          params.wildcard = actual.slice(i).join("/");
          return params;
        }
        if (i >= actual.length) {
          return null;
        }
        if (seg.startsWith(":")) {
          params[seg.slice(1)] = actual[i];
        } else if (seg !== actual[i]) {
          return null;
        }
      }
      if (actual.length !== parts.length) {
        return null;
      }
      return params;
    },
  };
}
