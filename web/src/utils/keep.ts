// keep is after, with before's object in place of each item equal to it by id and value: a list
// rebuilt from an event keeps the objects that didn't change, so what renders them can skip them.
export function keep<T extends { id: string | number }>(before: T[] | undefined, after: T[]): T[] {
  const old = new Map(before?.map((item) => [item.id, item]));
  return after.map((item) => {
    const prev = old.get(item.id);
    return prev !== undefined && JSON.stringify(prev) === JSON.stringify(item) ? prev : item;
  });
}
