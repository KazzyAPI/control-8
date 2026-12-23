const PREFIX = 'c8:draft:'

/**
 * Keeps an unfinished form in this tab, so that a reload does not lose it. A browser that refuses to store anything only means that
 * there is no draft.
 */
export function draftOf<T extends object>(name: string) {
  const key = PREFIX + name
  return {
    read: (): T | null => JSON.parse(sessionStorage.getItem(key) ?? 'null') as T | null,
    write: (form: T) => {
      try {
        sessionStorage.setItem(key, JSON.stringify(form))
      } catch {
        sessionStorage.removeItem(key)
      }
    },
    clear: () => sessionStorage.removeItem(key),
  }
}

/** Forgets every draft of this tab, so that the next person on it finds none. */
export const clearDrafts = () =>
  Object.keys(sessionStorage)
    .filter((key) => key.startsWith(PREFIX))
    .forEach((key) => sessionStorage.removeItem(key))
