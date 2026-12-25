import { FormInput } from "@/components/FormInput";
import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { endsDaysLater, type MeetingFormData } from "@/models/Meeting";

// The day and the times it starts and ends, in the zone the browser runs in.
export const MeetingWhenFields = () => {
  const { control, watch } = useFormDialogContext<MeetingFormData>();
  const [start, end, overnight, full_days] = watch(["start", "end", "overnight", "full_days"]);
  const later = endsDaysLater({ start, end, overnight, full_days });
  const endsLabel = later > 1 ? `Ends +${later} days` : "Ends next day";
  return (
    <div className="grid grid-cols-[1.4fr_1fr_1fr] items-start gap-3">
      <FormInput control={control} name="date" type="date" label="Day" />
      <FormInput control={control} name="start" type="time" label="Starts" />
      <FormInput control={control} name="end" type="time" label={later > 0 ? endsLabel : "Ends"} />
    </div>
  );
};
