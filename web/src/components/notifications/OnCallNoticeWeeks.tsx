import { OnCallWeeks } from "@/components/settings/OnCallWeeks";
import { useFetchOnCall } from "@/hooks/OnCallHooks";

interface OnCallNoticeWeeksProps {
  projectId: string;
}

// The weeks in the notice itself: a role that only takes turns can't open the project's settings, where the same list is.
export const OnCallNoticeWeeks = ({ projectId }: OnCallNoticeWeeksProps) => {
  const { data: onCall } = useFetchOnCall(projectId);
  if (!onCall?.weeks?.length) return null;
  return (
    <div className="mx-auto w-full max-w-md px-6 pb-10">
      <OnCallWeeks projectId={projectId} weeks={onCall.weeks} people={onCall.people ?? []} />
    </div>
  );
};
