import { InterviewTemplateField } from "@/components/settings/InterviewTemplateField";
import { MentionChipField } from "@/components/settings/MentionChipField";
import { Textarea } from "@/components/ui/textarea";
import type { TemplateKind } from "@/models/Template";

interface TemplateBodyFieldProps {
  kind: TemplateKind;
  id: string;
  value: string;
  onChange: (value: string) => void;
  questionCount?: number;
  error?: Error | null;
}

const PLAIN: Partial<Record<TemplateKind, { label: string; rows: number; placeholder?: string; className?: string }>> = {
  play_instructions: { label: "Instructions", rows: 6, placeholder: "What the Agent should do on this run" },
  ticket_body: { label: "Template (markdown)", rows: 12, placeholder: "## Why\n\n## Acceptance criteria", className: "font-mono text-xs" },
  memory: { label: "Memory (SKILL.md)", rows: 14, className: "font-mono text-xs" },
  agent_prompt: { label: "Text", rows: 8, placeholder: "What the Agent reads at this point in every prompt" },
};

// The same field each kind is edited with in a workspace or project, so the instance editor reads the same.
export const TemplateBodyField = ({ kind, id, value, onChange, questionCount = 0, error = null }: TemplateBodyFieldProps) => {
  const plain = PLAIN[kind];
  return (
    <>
      {kind === "interview" && (
        <InterviewTemplateField id={id} value={value} onChange={onChange} questionCount={questionCount} error={error} />
      )}
      {kind === "mention_chip" && <MentionChipField id={id} value={value} onChange={onChange} />}
      {plain && (
        <div className="space-y-2">
          <label htmlFor={id} className="text-sm font-medium">
            {plain.label}
          </label>
          <Textarea id={id} value={value} onChange={(e) => onChange(e.target.value)} rows={plain.rows} placeholder={plain.placeholder} className={plain.className} />
        </div>
      )}
    </>
  );
};
