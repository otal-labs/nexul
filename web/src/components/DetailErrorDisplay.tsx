import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ErrorScreen } from "@/components/ErrorScreen";
import { PageBreadcrumb } from "@/components/PageBreadcrumb";
import { useEmbeddedCrumbs } from "@/hooks/useEmbeddedCrumbs";
import { isMissing } from "@/utils/isMissing";

interface DetailErrorDisplayProps {
  error: unknown;
  // Embedded in another page (Inbox's split view): a missing item says so there, with the way back, not on a whole not-found page.
  embedded?: boolean;
}

// A detail page's own query error: the app's not-found page for a missing item, the error box for anything else.
export const DetailErrorDisplay = ({ error, embedded = false }: DetailErrorDisplayProps) => {
  const missing = isMissing(error);
  const crumbs = useEmbeddedCrumbs([]);
  return (
    <>
      {missing && !embedded && <ErrorScreen />}
      {missing && embedded && (
        <div className="space-y-4 px-4 py-2">
          <PageBreadcrumb crumbs={crumbs} />
          <ErrorDisplay error={error} title="This isn't here any more" message="It was deleted, or you can no longer open it." />
        </div>
      )}
      {!missing && <ErrorDisplay error={error} />}
    </>
  );
};
