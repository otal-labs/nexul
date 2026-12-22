export const sameValue = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

// The fields of `after` that differ from `before`; fields named together go together when either changed.
export const changesBetween = <T extends object>(before: T, after: T, together: (keyof T)[][] = []): Partial<T> => {
  const changed = (key: keyof T) => !sameValue(before[key], after[key]);
  const goes = (key: keyof T) => changed(key) || together.some((group) => group.includes(key) && group.some(changed));
  return Object.fromEntries(Object.entries(after).filter(([key]) => goes(key as keyof T))) as Partial<T>;
};

// Sends a form's edits as a patch, so a field its person left alone never overwrites someone else's change.
// Resolves to undefined, sending nothing, when nothing was edited.
export const sendChanges = async <T extends object, R>(
  before: T,
  after: T,
  send: (changes: Partial<T>) => Promise<R>,
  together: (keyof T)[][] = [],
): Promise<R | undefined> => {
  const changes = changesBetween(before, after, together);
  return Object.keys(changes).length > 0 ? send(changes) : undefined;
};
