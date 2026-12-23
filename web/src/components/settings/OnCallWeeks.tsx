import { shownWeeks, type OnCallWeek } from "@nexul/client-core/onCall";

import { OnCallWeekRow } from "@/components/settings/OnCallWeekRow";
import { useFetchMe } from "@/hooks/AuthHooks";

interface OnCallWeeksProps {
  projectId: string;
  weeks: OnCallWeek[];
  people: string[];
}

// Who has each week and why, with what the viewer can do about their own.
export const OnCallWeeks = ({ projectId, weeks, people }: OnCallWeeksProps) => {
  const { data: me } = useFetchMe();
  const login = me?.user.login ?? "";
  return (
    <ul className="divide-y divide-border">
      {shownWeeks(weeks, login).map((week) => (
        <OnCallWeekRow key={week.starts_at} projectId={projectId} week={week} me={login} others={people.filter((p) => p !== week.login)} />
      ))}
    </ul>
  );
};
