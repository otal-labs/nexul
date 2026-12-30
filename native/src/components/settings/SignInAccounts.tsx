import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Group } from "@/components/Group";
import { Row } from "@/components/Row";
import { Text } from "@/components/ui/text";
import { useFetchIdentities } from "@/hooks/AuthHooks";
import { providerLabel } from "@/models/User";

// The accounts that sign this person in; linking and unlinking stay on the web.
export const SignInAccounts = () => {
  const { data, error } = useFetchIdentities();
  return (
    <>
      {error && <ErrorDisplay error={error} />}
      {data && data.identities.length > 0 && (
        <Group title="Sign-in accounts">
          {data.identities.map((identity) => (
            <Row key={identity.provider} title={providerLabel[identity.provider] ?? identity.provider} trailing={<Text className="text-body text-muted-foreground">{identity.username || identity.login || identity.name}</Text>} />
          ))}
        </Group>
      )}
    </>
  );
};
