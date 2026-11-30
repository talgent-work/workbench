import { useCallback, useEffect, useRef, useState } from "react";
import { ResultStatus } from "@talgent/contracts/dispatcher/public/v1/unified_message_pb";

/** What a Turn's end is called when the owner is told of it. */
export function turnEndedText(status: ResultStatus) {
  switch (status) {
    case ResultStatus.SUCCESS: return "Turn finished";
    case ResultStatus.FAILED: return "Turn failed";
    case ResultStatus.TIMED_OUT: return "Turn timed out";
    case ResultStatus.REQUIRES_INPUT: return "Turn waiting for input";
    default: return "Turn stopped";
  }
}

/**
 * The events a Work's owner needs, each announced once through one polite live
 * region. An event that needs the owner (`mark`) while the page is hidden also
 * marks the document title until the page is shown again.
 */
export function useOwnerAnnouncements() {
  const [announcement, setAnnouncement] = useState({ text: "", count: 0 });
  // The title as it was before the first mark; null while unmarked.
  const original = useRef<string | null>(null);
  useEffect(() => {
    const restore = () => {
      if (original.current === null) return;
      document.title = original.current;
      original.current = null;
    };
    const onVisibility = () => { if (!document.hidden) restore(); };
    document.addEventListener("visibilitychange", onVisibility);
    return () => { document.removeEventListener("visibilitychange", onVisibility); restore(); };
  }, []);
  const announce = useCallback((text: string, mark?: string) => {
    setAnnouncement(current => ({ text, count: current.count + 1 }));
    if (!mark || !document.hidden) return;
    original.current ??= document.title;
    document.title = `${mark} · ${original.current}`;
  }, []);
  // The same words twice still change the region, so both are read.
  return { text: announcement.text ? `${announcement.text}${announcement.count % 2 ? "" : " "}` : "", announce };
}
