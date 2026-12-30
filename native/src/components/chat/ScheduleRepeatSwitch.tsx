import type { Repeat } from "@nexul/client-core/calendar";

import { Segments, type Segment } from "@/components/Segments";

const REPEATS: Segment<Repeat>[] = [
  { value: "none", label: "Once" },
  { value: "daily", label: "Daily" },
  { value: "weekly", label: "Weekly" },
  { value: "monthly", label: "Monthly" },
];

// Once, or how often it posts again; a monthly one skips a month without its day.
export const ScheduleRepeatSwitch = ({ value, onChange }: { value: Repeat; onChange: (repeat: Repeat) => void }) => (
  <Segments label="Repeats" segments={REPEATS} value={value} onChange={onChange} className="-mx-5" />
);
