import { ExternalLink } from "lucide-react";

import type { NewServiceAccount } from "@nexul/client-core/newService";

import { InlineNotice } from "@/components/InlineNotice";
import { Button } from "@/components/ui/button";

const allows = "It also lets the App delete repositories. Nexul uses it to make this one, and for nothing else.";

const words = {
  app: {
    title: "The GitHub App doesn't ask for Administration yet",
    body: (login: string) => `Making a repository takes it. ${allows} The App's owner sets it to Read and write, then ${login} accepts.`,
    action: "Open the App's permissions",
  },
  account: {
    title: "Administration isn't accepted yet",
    body: (login: string) => `The GitHub App asks ${login} for it to make a repository. ${allows}`,
    action: "Review it on GitHub",
  },
  key: {
    title: "Add the GitHub App's private key first",
    body: () => "It is in Settings, under Connectors. Without it, machines clone with a wider sign-in, which must not be able to delete repositories.",
    action: "",
  },
};

interface NewServiceAccessNoticeProps {
  account: NewServiceAccount;
}

// Who has to give the GitHub App the permission a new repository takes, and where. The page looks again when it is back in front.
export const NewServiceAccessNotice = ({ account }: NewServiceAccessNoticeProps) => {
  if (account.access === "ready") return null;
  const { title, body, action } = words[account.access];
  return (
    <InlineNotice title={title} tone="warning">
      <p>{body(account.login)}</p>
      {account.page && (
        <Button asChild variant="outline" size="sm" className="mt-2">
          <a href={account.page} target="_blank" rel="noreferrer">
            {action}
            <ExternalLink className="size-3.5" aria-hidden />
          </a>
        </Button>
      )}
    </InlineNotice>
  );
};
