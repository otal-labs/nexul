import { useLocation } from "react-router";

import { errorMessage } from "@/api/client";
import { SignedOutFrame } from "@/components/auth/SignedOutFrame";
import { SignedOutHeader } from "@/components/auth/SignedOutHeader";
import { InlineNotice } from "@/components/InlineNotice";
import { Button } from "@/components/ui/button";
import { useUnsubscribe } from "@/hooks/EmailHooks";

// A button, not a visit, turns mail off, so a mail scanner that opens the link changes nothing.
export const UnsubscribePage = () => {
  const token = useLocation().hash.replace(/^#/, "");
  const unsubscribe = useUnsubscribe();

  return (
    <SignedOutFrame card>
      {unsubscribe.isSuccess && <SignedOutHeader title="Missed-item emails are off" subtitle="Nothing more goes to this address. Turn them back on in Settings, Notifications." />}
      {!unsubscribe.isSuccess && (
        <div className="space-y-4">
          <SignedOutHeader title="Stop missed-item emails?" subtitle="The address this link was mailed to gets no more of them." />
          {unsubscribe.error != null && <InlineNotice title="This link doesn't work">{errorMessage(unsubscribe.error)}</InlineNotice>}
          <Button type="button" className="w-full" disabled={token === ""} loading={unsubscribe.isPending} onClick={() => unsubscribe.mutate(token)}>
            Stop these emails
          </Button>
        </div>
      )}
    </SignedOutFrame>
  );
};
