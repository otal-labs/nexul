import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Row } from "@/components/Row";
import { Well } from "@/components/Well";
import { useFetchIdentities } from "@/hooks/AuthHooks";
import { providerLabel } from "@/models/User";

// The accounts that sign this person in; linking and unlinking stay on the web.
export const SignInAccounts = () => {
  const { data, error } = useFetchIdentities();
  return (
    <>
      {error && <ErrorDisplay error={error} />}
      {data && data.identities.length > 0 && (
        <Well title="Sign-in accounts">
          {data.identities.map((identity) => (
            <Row key={identity.provider} inset title={providerLabel[identity.provider] ?? identity.provider} trailing={identity.username || identity.login || identity.name} />
          ))}
        </Well>
      )}
    </>
  );
};
