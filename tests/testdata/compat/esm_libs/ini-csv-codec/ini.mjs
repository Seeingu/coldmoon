export class IniParseError extends Error {
  constructor(line, message) {
    super(`line ${line}: ${message}`);
    this.name = "IniParseError";
    this.line = line;
  }
}

export function parseINI(text) {
  const result = {};
  let section = "";
  const lines = text.split(/\r?\n/);
  for (let i = 0; i < lines.length; i++) {
    const raw = lines[i].trim();
    if (raw === "" || raw.startsWith("#") || raw.startsWith(";")) {
      continue;
    }
    if (raw.startsWith("[")) {
      if (!raw.endsWith("]")) {
        throw new IniParseError(i + 1, "unterminated section header");
      }
      section = raw.slice(1, -1).trim();
      if (!Object.hasOwn(result, section)) {
        result[section] = {};
      }
      continue;
    }
    const eq = raw.indexOf("=");
    if (eq <= 0) {
      throw new IniParseError(i + 1, "expected key=value pair");
    }
    const key = raw.slice(0, eq).trim();
    const val = raw.slice(eq + 1).trim();
    if (section === "") {
      result[key] = val;
    } else {
      result[section][key] = val;
    }
  }
  return result;
}

export function stringifyINI(obj) {
  const out = [];
  for (const [k, v] of Object.entries(obj)) {
    if (v !== null && typeof v === "object") {
      out.push(`[${k}]`);
      for (const [sk, sv] of Object.entries(v)) {
        out.push(`${sk} = ${String(sv)}`);
      }
    } else {
      out.push(`${k} = ${String(v)}`);
    }
  }
  return out.join("\n");
}
