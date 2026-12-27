import { parseSemver } from "./parse.js";

export function compareSemver(a, b) {
  var va = typeof a == "string" ? parseSemver(a) : a;
  var vb = typeof b == "string" ? parseSemver(b) : b;
  if (va == null || vb == null) {
    throw new TypeError("invalid semver");
  }
  if (va.major != vb.major) return va.major < vb.major ? -1 : 1;
  if (va.minor != vb.minor) return va.minor < vb.minor ? -1 : 1;
  if (va.patch != vb.patch) return va.patch < vb.patch ? -1 : 1;
  if (va.pre == vb.pre) return 0;
  if (va.pre == "") return 1;
  if (vb.pre == "") return -1;
  return va.pre < vb.pre ? -1 : 1;
}

export function sortVersions(list) {
  return list.slice().sort(compareSemver);
}
