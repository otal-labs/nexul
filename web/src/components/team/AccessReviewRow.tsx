import { PersonAvatar } from "@/components/PersonAvatar";
import { OverflowCount } from "@/components/OverflowCount";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { AccountStatusLabel } from "@/components/team/AccountStatusLabel";
import { TeamAccountActions } from "@/components/team/TeamAccountActions";
import { tokenKindLabel, type AccessReviewPerson, type AccessReviewToken } from "@/models/AccessReview";
import { personName } from "@/utils/TeamUtility";
import { formatRelativeTime } from "@/utils/TimeUtility";

const roleText = (role: AccessReviewPerson["roles"][number]) => `${role.role_name} in ${role.workspace_name}`;

// The keys a token is held to, the first then a count whose tooltip names the rest; a deleted project has no key.
const AccessReviewProjects = ({ token }: { token: AccessReviewToken }) => {
  const [first, ...rest] = token.project_keys;
  const unnamed = token.project_ids.length > 0 && !first;
  return (
    <span className="flex w-24 shrink-0 items-baseline gap-1 tabular-nums">
      {token.project_ids.length === 0 && "Every project"}
      {first && <span className="truncate text-foreground">{first}</span>}
      {rest.length > 0 && <OverflowCount label={`${rest.length} more ${rest.length === 1 ? "project" : "projects"}`} items={rest} />}
      {unnamed && "No project left"}
    </span>
  );
};

const AccessReviewTokenRow = ({ token }: { token: AccessReviewToken }) => (
  <li className="flex min-w-0 items-center gap-3 text-xs text-muted-foreground">
    <span dir="auto" className="min-w-0 flex-1 truncate text-foreground" title={token.name}>
      {token.name}
    </span>
    <span className="w-28 shrink-0">{tokenKindLabel[token.kind]}</span>
    <AccessReviewProjects token={token} />
    <span className="w-28 shrink-0 text-right tabular-nums">
      {token.stale && <SettingsStatus tone="warning">{token.last_used_at ? `Used ${formatRelativeTime(token.last_used_at)}` : "Never used"}</SettingsStatus>}
      {!token.stale && token.last_used_at && `Used ${formatRelativeTime(token.last_used_at)}`}
      {!token.stale && !token.last_used_at && "Not used yet"}
    </span>
  </li>
);

// One account: what it holds and when it was last used, with the existing Disable and Remove beside it.
export const AccessReviewRow = ({ person }: { person: AccessReviewPerson }) => {
  const [first, ...rest] = person.roles;
  const workspaces = [...new Set(person.roles.map((role) => role.workspace_name))];
  return (
    <li className="space-y-2 py-3" data-stale={person.stale || undefined}>
      <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2">
        <PersonAvatar login={person.login} name={personName(person)} src={person.avatar_url} className="size-8 shrink-0" />
        <span className="min-w-0 flex-1 space-y-0.5">
          <span className="flex min-w-0 items-center gap-2">
            <span dir="auto" className="truncate text-sm font-medium" title={personName(person)}>
              {personName(person)}
            </span>
            <AccountStatusLabel status={person.status} />
            {person.stale && <SettingsStatus tone="warning">Stale</SettingsStatus>}
          </span>
          <span className="flex min-w-0 items-center gap-x-4 text-xs whitespace-nowrap text-muted-foreground">
            <span className="flex min-w-0 items-baseline gap-1">
              {!first && <span>No roles</span>}
              {first && <span className="truncate">{roleText(first)}</span>}
              {rest.length > 0 && <OverflowCount label={`${rest.length} more ${rest.length === 1 ? "role" : "roles"}`} items={rest.map(roleText)} />}
            </span>
            <span className="tabular-nums">
              {person.signed_in_at && `Signed in ${formatRelativeTime(person.signed_in_at)}`}
              {!person.signed_in_at && "No live sign-in"}
            </span>
          </span>
        </span>
        <TeamAccountActions person={{ ...person, workspaces }} />
      </div>
      {person.tokens.length > 0 && (
        <ul aria-label={`Tokens of ${personName(person)}`} className="space-y-1.5 pl-12">
          {person.tokens.map((token) => (
            <AccessReviewTokenRow key={token.id} token={token} />
          ))}
        </ul>
      )}
    </li>
  );
};
