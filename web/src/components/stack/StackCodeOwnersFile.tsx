import { codeOwnersCounts, codeOwnersWhere, type CodeOwnersFile } from "@nexul/client-core/stackOwnership";

import { InlineNotice } from "@/components/InlineNotice";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { countLabel } from "@/utils/CountUtility";

// A long file shows its first lines; the rest still apply.
const SHOWN_LINES = 50;

interface StackCodeOwnersFileProps {
  file: CodeOwnersFile;
}

// Each owner shows the member it maps to through a linked GitHub account, or that it maps to nobody: never a guess.
export const StackCodeOwnersFile = ({ file }: StackCodeOwnersFileProps) => {
  const lines = file.lines ?? [];
  const where = codeOwnersWhere(file);
  if (file.problem) return <InlineNotice tone="warning" title={`CODEOWNERS of ${where} can't be used`}>{file.problem}</InlineNotice>;
  if (!file.found) return <InlineNotice tone="info" title={`${where} has no CODEOWNERS`}>GitHub's places for it are .github/, the root and docs/.</InlineNotice>;

  return (
    <div className="space-y-2">
      <p className="text-xs text-muted-foreground">
        CODEOWNERS of {where}: {codeOwnersCounts(file)}.
        {file.unmapped.length > 0 && ` ${file.unmapped.length} owners map to nobody: a GitHub user maps once they link that account to sign in here.`}
      </p>
      <ul className={settingsListClass} aria-label="CODEOWNERS rules">
        {lines.slice(0, SHOWN_LINES).map((line) => (
          <li key={line.line} className="flex min-w-0 flex-wrap items-baseline gap-x-3 gap-y-1 py-1.5 text-xs">
            <span className="w-10 shrink-0 font-mono text-muted-foreground tabular-nums">{line.line}</span>
            <span className="min-w-0 break-all font-mono text-foreground">{line.pattern}</span>
            <span className="flex min-w-0 flex-wrap gap-x-2">
              {line.owners.length === 0 && <span className="text-muted-foreground">no owner</span>}
              {line.owners.map((owner) => (
                <span key={owner} className="font-mono">
                  {owner}
                  {file.mapped[owner] && <span className="text-muted-foreground"> → {file.mapped[owner]}</span>}
                  {!file.mapped[owner] && <span className="text-warning"> unmapped</span>}
                </span>
              ))}
            </span>
          </li>
        ))}
      </ul>
      {lines.length > SHOWN_LINES && <p className="text-xs text-muted-foreground">and {countLabel(lines.length - SHOWN_LINES, "more rule", "more rules")}</p>}
    </div>
  );
};
