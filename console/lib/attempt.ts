// Runs a gateway call for a page: the value, or the fallback plus the error message to show.
export async function attempt<T>(p: Promise<T>, fallback: T): Promise<[T, string]> {
  try {
    return [await p, ""];
  } catch (e) {
    return [fallback, e instanceof Error ? e.message : String(e)];
  }
}
