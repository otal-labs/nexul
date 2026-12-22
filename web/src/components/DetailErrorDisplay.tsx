import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ErrorScreen } from "@/components/ErrorScreen";
import { isMissing } from "@/utils/isMissing";

interface DetailErrorDisplayProps {
  error: unknown;
  // Embedded in another page (Inbox's split view): a missing item is an error box there, not a whole not-found page.
  embedded?: boolean;
}

// A detail page's own query error: the app's not-found page for a missing item, the error box for anything else.
export const DetailErrorDisplay = ({ error, embedded = false }: DetailErrorDisplayProps) => {
  const notFound = !embedded && isMissing(error);
  return (
    <>
      {notFound && <ErrorScreen />}
      {!notFound && <ErrorDisplay error={error} />}
    </>
  );
};
