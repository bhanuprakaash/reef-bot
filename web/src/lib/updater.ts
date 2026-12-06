import { useQuery } from "@tanstack/react-query";
import { check } from "@tauri-apps/plugin-updater";
import { inApp } from "@/lib/tauri";

const day = 24 * 60 * 60 * 1000;

// Looks for a new version of the app when it starts and every 24 h, with Settings open or not.
// Settings reads the same query, and Check now refetches it.
export function useUpdate() {
  return useQuery({
    queryKey: ["update"],
    queryFn: () => check(),
    enabled: inApp,
    staleTime: Number.POSITIVE_INFINITY,
    retry: false,
    retryOnMount: false,
    refetchInterval: day,
    refetchIntervalInBackground: true,
  });
}
