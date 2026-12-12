import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { disable, enable, isEnabled } from "@tauri-apps/plugin-autostart";
import { Switch } from "@/components/switch";
import { said } from "@/lib/api-client";
import { Row, sub } from "@/modules/settings/components/page";

// Whether the app is a login item. Only the app has one: General shows this row there alone.
export function OpenAtLogin() {
  const queryClient = useQueryClient();
  const { data: on } = useQuery({ queryKey: ["open-at-login"], queryFn: isEnabled });
  const set = useMutation({
    mutationFn: (next: boolean) => (next ? enable() : disable()),
    onSettled: () => queryClient.invalidateQueries({ queryKey: ["open-at-login"] }),
  });
  return (
    <Row
      label="Open at login"
      action={
        <Switch
          aria-label="Open at login"
          checked={on ?? false}
          disabled={on === undefined || set.isPending}
          onChange={set.mutate}
        />
      }
    >
      <span className={sub}>Routines only run while Reef is running.</span>
      {set.error && (
        <span role="alert" className="text-[12.5px] text-danger">
          {said(set.error)}
        </span>
      )}
    </Row>
  );
}
