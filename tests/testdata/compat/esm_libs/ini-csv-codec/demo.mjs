import { IniParseError, parseINI, stringifyINI, getIn } from "./index.mjs";

const input = `
# sample config
name = coldmoon
[runtime]
mode = strict
label = 月光
`;
const parsed = parseINI(input);
console.log(getIn(parsed, "name"), getIn(parsed, "runtime.mode"), getIn(parsed, "runtime.label"), getIn(parsed, "missing.x", "fb"));
console.log(stringifyINI({ mode: "strict", db: { host: "localhost" } }).replaceAll("\n", "|"));
try {
  parseINI("[unterminated");
} catch (err) {
  console.log(err instanceof IniParseError, err.name, err.line);
}
