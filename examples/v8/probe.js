function add(a, b) { return a + b; }
function pt(o) { return o.x + o.y; }
let s = 0;
for (let i = 0; i < 200000; i++) {
  s = add(s, i);
  s += pt({x: i, y: 1});
}
console.log(s);
console.log(add("a", "b"));
