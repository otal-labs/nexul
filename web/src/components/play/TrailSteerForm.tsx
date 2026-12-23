import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";

import { TeammatesSteerSwitch } from "@/components/play/TeammatesSteerSwitch";
import { FormTextarea } from "@/components/ticket/FormTextarea";
import { Button } from "@/components/ui/button";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useLiveTeammatesSteer, useSteerTrail } from "@/hooks/TrailHooks";
import { SteerTrailFormSchema, type SteerTrailFormData, type Trail } from "@/models/Trail";

interface TrailSteerFormProps {
  trail: Trail;
}

// Steers a running run between its steps: its starter always, a teammate once the starter lets teammates steer it.
// The starter's switch, and a plays:write holder's way to turn it off, sit beside Send.
export const TrailSteerForm = ({ trail }: TrailSteerFormProps) => {
  const { data: me } = useFetchMe();
  const teammates = useLiveTeammatesSteer(trail);
  const steer = useSteerTrail();
  const form = useForm<SteerTrailFormData>({ defaultValues: { message: "" }, resolver: zodResolver(SteerTrailFormSchema) });
  const starter = me?.user?.id === trail.starter_id;

  if (!starter && !teammates) return null;

  const send = ({ message }: SteerTrailFormData) =>
    steer.mutate({ trailId: trail.id, message }, { onSuccess: () => form.reset() });

  return (
    <form onSubmit={form.handleSubmit(send)} className="dialog-tray sticky bottom-0 space-y-2 border-t border-border px-6 py-4">
      <FormTextarea
        control={form.control}
        name="message"
        label="Steer this run"
        placeholder="The agent reads it before its next step."
        rows={2}
        className="resize-none"
      />
      <div className="flex items-center justify-between gap-3">
        <TeammatesSteerSwitch trail={trail} />
        <Button type="submit" size="sm" className="ml-auto" disabled={steer.isPending}>
          {steer.isPending ? "Sending…" : "Send"}
        </Button>
      </div>
    </form>
  );
};
