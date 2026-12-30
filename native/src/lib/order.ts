// For timestamps and day keys. Hermes on Android answers localeCompare in Java and makes a collator for every pair, about 2,900 to sort 390 threads.
export const ascending = (a: string, b: string): number => Number(a > b) - Number(a < b);
