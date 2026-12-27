import { parseSemver, compareSemver, sortVersions } from "./index.js";

var versions = ["2.0.0", "1.0.0-alpha", "1.0.0", "v0.9.1", "1.0.0-beta"];
console.log("sorted:", sortVersions(versions).join(","));
console.log("cmp:", compareSemver("1.2.3", "1.2.10"));
console.log("bad:", parseSemver("nope") == null);
console.log("nullType:", typeof parseSemver("nope"));
