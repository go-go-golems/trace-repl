const N = 900;
// mandel: the Mandelbrot set in doubles, one row of a 256 x 256 grid per unit (rows in a stride-37 order), at most 50
// iterations a point; the sum of the iteration counts.
function point(cr, ci) {
  let zr = 0;
  let zi = 0;
  let k = 0;
  while (k < 50 && zr * zr + zi * zi <= 4) {
    const t = zr * zr - zi * zi + cr;
    zi = 2 * zr * zi + ci;
    zr = t;
    k++;
  }
  return k;
}
function run(n) {
  let s = 0;
  for (let r = 0; r < n; r++) {
    const ci = -1.25 + (2.5 * ((r * 37) % 256)) / 256;
    for (let x = 0; x < 256; x++) s += point(-2 + (2.5 * x) / 256, ci);
  }
  return s;
}
console.log(run(N));
