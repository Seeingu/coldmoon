function sum(a, b) {
  var getArgs = () => arguments;
  var acc = 0;
  for (var i = 0; i < getArgs().length; i++) {
    acc += getArgs()[i];
  }
  return acc;
}

function zero() {
  return arguments.length;
}

var pick = function (a, b, c) {
  return arguments[2];
};

console.log(sum(1, 2, 3, 4), sum.length, zero(5, 6), zero.length, pick(7, 8, 9), pick.length);
