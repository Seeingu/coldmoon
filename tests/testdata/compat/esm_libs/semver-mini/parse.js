export function parseSemver(input) {
  if (typeof input != "string") {
    return null;
  }
  var trimmed = input.trim();
  if (trimmed.startsWith("v")) {
    trimmed = trimmed.slice(1);
  }
  var parts = trimmed.split("-");
  var core = parts[0].split(".");
  if (core.length != 3) {
    return null;
  }
  var major = Number(core[0]);
  var minor = Number(core[1]);
  var patch = Number(core[2]);
  if (Number.isNaN(major) || Number.isNaN(minor) || Number.isNaN(patch)) {
    return null;
  }
  var pre = parts.length > 1 ? parts.slice(1).join("-") : "";
  return { major: major, minor: minor, patch: patch, pre: pre };
}
