export type Request = <T>(path: string, body?: Record<string, unknown>, method?: string, signal?:AbortSignal) => Promise<T>;
