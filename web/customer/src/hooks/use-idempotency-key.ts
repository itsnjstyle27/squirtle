import { useState } from "react";
import { ApiError } from "@/lib/api";

/**
 * One Idempotency-Key per attempt. Double clicks and retries after a lost
 * answer reuse it, so nothing is created twice. Once the server has turned the
 * request down, it would only replay that answer: call renew from onError to
 * give the next attempt its own key.
 */
export function useIdempotencyKey() {
  const [key, setKey] = useState(() => crypto.randomUUID());
  const renew = (err: unknown) => {
    const refused = err instanceof ApiError && err.status >= 400 && err.status < 500;
    if (refused && err.kind !== "idempotency-key-in-progress") setKey(crypto.randomUUID());
  };
  return [key, renew] as const;
}
