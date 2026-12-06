static int square(int x) { return x * x; }

int sum_squares(const int *a, int n) {
  int s = 0;
  for (int i = 0; i < n; i++)
    s += square(a[i]);
  return s;
}

int count_matches(const char *s, char c) {
  int n = 0;
  while (*s) {
    if (*s == c) n++;
    s++;
  }
  return n;
}
