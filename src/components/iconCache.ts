// Map iteration order tracks least-recently used entries. Pending requests
// share the budget, so scrolling through a long list stays bounded.
export class IconCache<T> {
  private readonly entries = new Map<string,T>();

  get(key: string) {
    const value = this.entries.get(key);
    if (value !== undefined) this.set(key,value);
    return value;
  }

  set(key: string, value: T) {
    this.entries.delete(key);
    if (this.entries.size >= 256) this.entries.delete(this.entries.keys().next().value!);
    this.entries.set(key,value);
  }

  discard(key: string, value: T) {
    if (this.entries.get(key) === value) this.entries.delete(key);
  }
}
