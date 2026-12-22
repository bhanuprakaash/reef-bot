import { useCallback, useEffect, useRef, useState } from "react";

// A drop shorter than this is not told: the browser opens a dropped stream again by itself.
const tellAfter = 1500;
const retryAfter = 3000;

// Stream is whether a live stream is down, and a way to open it again now.
export type Stream = { lost: boolean; reconnect: () => void };

// useStream reads one kind of event from a server stream while the component is mounted. A stream
// the server refused is one the browser gives up on, so it is opened again here.
export function useStream(url: string, event: string, onData: (data: string) => void): Stream {
  const [lost, setLost] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const read = useRef(onData);
  read.current = onData;

  // biome-ignore lint/correctness/useExhaustiveDependencies: a new attempt opens the stream again
  useEffect(() => {
    const events = new EventSource(url);
    let tell: ReturnType<typeof setTimeout> | undefined;
    let retry: ReturnType<typeof setTimeout> | undefined;
    events.addEventListener(event, (e) => {
      clearTimeout(tell);
      tell = undefined;
      setLost(false);
      read.current(e.data);
    });
    events.onerror = () => {
      tell ??= setTimeout(() => setLost(true), tellAfter);
      if (events.readyState === EventSource.CLOSED) {
        retry = setTimeout(() => setAttempt((n) => n + 1), retryAfter);
      }
    };
    return () => {
      clearTimeout(tell);
      clearTimeout(retry);
      events.close();
    };
  }, [url, event, attempt]);

  return { lost, reconnect: useCallback(() => setAttempt((n) => n + 1), []) };
}
