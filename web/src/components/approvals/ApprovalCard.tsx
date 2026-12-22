import { ShieldQuestionIcon } from "lucide-react";

import type { Approval } from "@nexul/client-core/approval";
import { showInvisible } from "@nexul/client-core/visibleText";

import { ApprovalDecideForm } from "@/components/approvals/ApprovalDecideForm";
import { ApprovalStatusLine } from "@/components/approvals/ApprovalStatusLine";
import { microheaderClass } from "@/components/Microheader";

// One gated call: which token asked, the tool and its exact arguments, and the answer it waits on or got.
export const ApprovalCard = ({ approval }: { approval: Approval }) => (
  <article className="space-y-5 rounded-lg bg-card p-5 shadow-card ring-1 ring-border">
    <header className="flex items-start gap-3">
      <ShieldQuestionIcon className="mt-0.5 size-5 shrink-0 text-muted-foreground" aria-hidden />
      <div className="min-w-0 space-y-1">
        <h2 className="text-base font-medium break-words">
          {approval.token_name} asks to run <span className="font-mono">{approval.tool}</span>
        </h2>
        <ApprovalStatusLine approval={approval} />
      </div>
    </header>
    <section className="space-y-2">
      <h3 className={microheaderClass}>Arguments</h3>
      <pre className="max-h-96 overflow-auto rounded-md border border-border bg-surface-2 px-3 py-2 font-mono text-xs leading-relaxed whitespace-pre-wrap break-all">
        {showInvisible(JSON.stringify(approval.arguments, null, 2))}
      </pre>
    </section>
    {approval.status === "pending" && <ApprovalDecideForm approval={approval} />}
  </article>
);
