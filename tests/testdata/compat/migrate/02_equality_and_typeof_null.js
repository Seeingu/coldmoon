var side = 0;
function getNil() {
  side++;
  return null;
}

var wrapped = new String("coldmoon");
console.log(
  1 == "1",
  1 != "2",
  null == undefined,
  0 == false,
  "" == false,
  wrapped == "coldmoon",
  getNil() == null,
  side,
  typeof null,
  typeof null == "object",
  typeof 42 == "number"
);
