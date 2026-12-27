function outer(flag) {
  var before = x;
  if (flag) {
    var x = 10;
    var y = 20;
  } else {
    var x = 30;
  }
  var total = 0;
  for (var i = 0; i < 4; i++) {
    total += i;
  }
  var x = x + 1;
  return [before === undefined ? "undef" : before, x, y === undefined ? "undef" : y, i, total].join(",");
}

console.log(outer(true));
console.log(outer(false));
console.log(hoisted());
function hoisted() {
  var a = 1;
  var a = 2;
  return a;
}
