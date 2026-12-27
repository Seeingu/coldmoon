var x = 1;
with ({ y: 2 }) {
  eval("x + y");
}
var fn = new Function("a", "return a + 1");
delete x;
