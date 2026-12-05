export type DiffLine = { text: string; mark?: "add" | "del" };

// diffLines is the lines of after, with the lines of before that it dropped marked "del" and the
// lines it added marked "add", from the longest run of lines the two share.
export function diffLines(before: string, after: string): DiffLine[] {
  const a = before.split("\n");
  const b = after.split("\n");
  const run = Array.from({ length: a.length + 1 }, () => new Array<number>(b.length + 1).fill(0));
  for (let i = a.length - 1; i >= 0; i--) {
    for (let j = b.length - 1; j >= 0; j--) {
      run[i][j] = a[i] === b[j] ? run[i + 1][j + 1] + 1 : Math.max(run[i + 1][j], run[i][j + 1]);
    }
  }
  const out: DiffLine[] = [];
  let i = 0;
  let j = 0;
  while (i < a.length || j < b.length) {
    if (i < a.length && j < b.length && a[i] === b[j]) {
      out.push({ text: a[i] });
      i++;
      j++;
    } else if (j < b.length && (i === a.length || run[i][j + 1] >= run[i + 1][j])) {
      out.push({ text: b[j++], mark: "add" });
    } else {
      out.push({ text: a[i++], mark: "del" });
    }
  }
  return out;
}
