import { MAIL_LEVELS, mailLevelLabels, type MailLevel, type MailPreference } from "@nexul/client-core/mailPreference";
import { useRouter } from "expo-router";
import { useState } from "react";
import { View } from "react-native";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { PickerRow } from "@/components/PickerRow";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Text } from "@/components/ui/text";
import { useFetchMailPreference, useSetMailPreference } from "@/hooks/EmailHooks";

const MissedMailForm = ({ preference }: { preference: MailPreference }) => {
  const router = useRouter();
  const save = useSetMailPreference();
  // Only what the person touched is kept, so a refetch while the sheet is open still shows in the fields left alone.
  const [levelDraft, setLevel] = useState<MailLevel>();
  const [addressDraft, setAddress] = useState<string>();
  const level = levelDraft ?? preference.level;
  const address = addressDraft ?? preference.address;
  const changed = level !== preference.level || address.trim() !== preference.address;

  return (
    <>
      <Text className="px-5 pb-2 text-row text-muted-foreground">
        Inbox items still unread after 15 minutes, mailed in one batch with their titles and a link, never their text.
      </Text>
      <View role="radiogroup" aria-label="Send">
        {MAIL_LEVELS.map((value) => (
          <PickerRow key={value} label={mailLevelLabels[value]} selected={level === value} onPress={() => setLevel(value)} />
        ))}
      </View>
      <View className="gap-2 px-5 pt-3">
        <Text className="text-label font-medium text-muted-foreground">Address</Text>
        <Input
          value={address}
          onChangeText={setAddress}
          placeholder="alice@example.com"
          autoCapitalize="none"
          autoCorrect={false}
          keyboardType="email-address"
          textContentType="emailAddress"
          editable={!save.isPending}
          aria-label="Address"
        />
        <Text className="text-row text-muted-foreground">Every mail carries a link that turns these off.</Text>
      </View>
      {save.error && <ErrorDisplay error={save.error} className="px-5 pt-3" />}
      <View className="px-5 pt-4">
        <Button
          aria-busy={save.isPending}
          disabled={!changed || save.isPending}
          onPress={() => save.mutate({ address: address.trim(), level }, { onSuccess: () => router.back() })}
        >
          <Text>{save.isPending ? "Saving…" : "Save"}</Text>
        </Button>
      </View>
    </>
  );
};

// The form starts from the stored preference, so it mounts once that is read.
export const MissedMailSheet = () => {
  const { data, error, isPending } = useFetchMailPreference();
  return (
    <SheetBody>
      <SheetTitle title="Missed-item emails" />
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && <MissedMailForm preference={data} />}
    </SheetBody>
  );
};
