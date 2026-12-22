import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { useAttachmentBlob } from "@/hooks/AttachmentHooks";
import type { VisualImage } from "@/models/VisualCheck";

interface VisualDifferencesProps {
  before: VisualImage;
  after: VisualImage;
  name: string;
}

// The browser subtracts the two pictures: what differs is lit red over a dimmed copy of the new one.
export const VisualDifferences = ({ before, after, name }: VisualDifferencesProps) => {
  const was = useAttachmentBlob(before.src);
  const is = useAttachmentBlob(after.src);
  const error = was.error ?? is.error;
  if (error) return <ErrorDisplay error={error} />;
  if (!was.data || !is.data) return <LoadingDisplay />;

  return (
    <div role="img" aria-label={`${name}, with what changed marked`} className="relative isolate overflow-hidden rounded-md border border-border bg-media">
      <img src={is.data} alt="" className="w-full opacity-30 grayscale" />
      <div className="absolute inset-0 isolate mix-blend-screen">
        <div className="absolute inset-0 isolate brightness-[30] grayscale">
          <img src={was.data} alt="" className="absolute inset-x-0 top-0 w-full" />
          <img src={is.data} alt="" className="absolute inset-x-0 top-0 w-full mix-blend-difference" />
        </div>
        <div className="absolute inset-0 bg-destructive mix-blend-multiply" />
      </div>
    </div>
  );
};
