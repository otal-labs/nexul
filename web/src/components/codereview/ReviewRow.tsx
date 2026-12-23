import { GitPullRequestIcon } from "lucide-react";

import { splitOwner } from "@nexul/client-core/gitHosts";

import { ChecksBadge } from "@/components/codereview/ChecksBadge";
import { ReviewStatusBadge } from "@/components/codereview/ReviewStatusBadge";
import { ReviewerAvatars } from "@/components/codereview/ReviewerAvatars";
import type { CodeReview } from "@/models/CodeReview";

interface ReviewRowProps {
  review: CodeReview;
}

// Row pattern: hairline `divide-y`, background-lift-only hover, mono/tabular-nums for the id.
export const ReviewRow = ({ review }: ReviewRowProps) => (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-3 transition-colors duration-150 ease-standard hover:bg-accent">
      <GitPullRequestIcon className="size-4 shrink-0 text-muted-foreground" />
      {/* The badges wrap below before the pull request's name shrinks past reading. */}
      <span className="min-w-32 flex-1 truncate font-mono text-sm tabular-nums">
        {review.repo}#{review.pr_number}
      </span>
      {review.reviewer && (
        <span className="flex items-center gap-1.5">
          <ReviewerAvatars names={[review.reviewer]} github={splitOwner(review.repo).host === ""} />
          <span className="font-mono text-xs text-muted-foreground">by {review.reviewer}</span>
        </span>
      )}
      <span className="ml-auto flex items-center gap-3">
        <ChecksBadge checks={review.checks} runs={review.check_runs} />
        <ReviewStatusBadge status={review.status} />
      </span>
    </li>
);
