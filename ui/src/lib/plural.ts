/** "1 target", "3 targets"; pass the plural for irregular nouns. */
export function countOf(n: number, singular: string, plural = `${singular}s`): string {
  return `${n} ${n === 1 ? singular : plural}`
}
