import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { SOURCE_STANCE_LABEL, SOURCE_STANCES, type SourceStance } from "@/models/InterviewSource";

interface InterviewSourceStanceProps {
  value: SourceStance;
  onChange: (value: SourceStance) => void;
}

// Follow | Question as a segmented pair.
export const InterviewSourceStance = ({ value, onChange }: InterviewSourceStanceProps) => (
  <ToggleGroup
    type="single"
    variant="segmented"
    size="xs"
    aria-label="Stance for the new source"
    value={value}
    // Clicking the selected side reports it again, so a preselected default can be picked on purpose.
    onValueChange={(next) => onChange((next || value) as SourceStance)}
    className="shrink-0"
  >
    {SOURCE_STANCES.map((stance) => (
      <ToggleGroupItem key={stance} value={stance}>
        {SOURCE_STANCE_LABEL[stance]}
      </ToggleGroupItem>
    ))}
  </ToggleGroup>
);
