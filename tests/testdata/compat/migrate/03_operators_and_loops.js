var obj = { a: 1, b: 2 };
var deleted = delete obj.a;
var hadA = "a" in obj;
var hadB = "b" in obj;

var base = { inherited: 10 };
var child = Object.create(base);
child.own = 20;
Object.defineProperty(child, "hidden", { value: 99, enumerable: false });
var keys = [];
for (var k in child) {
  keys.push(k);
}

var count = 0;
do {
  count++;
} while (count < 3);

var undefVal = void count;
debugger;

var protoObj = { __proto__: { greeting: "hello" }, name: "cm" };
console.log(deleted, hadA, hadB, keys.join(","), count, undefVal === undefined, protoObj.greeting, protoObj.name);
