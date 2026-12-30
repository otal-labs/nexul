import { useRouter } from "expo-router";
import { View } from "react-native";

import { EmptyState } from "@/components/EmptyState";
import { Button } from "@/components/ui/button";
import { CircleQuestionMark } from "@/components/ui/glyphs";
import { Text } from "@/components/ui/text";

// A link the app has no screen for: the empty state, and the way back to the Inbox.
export const NotFoundScreen = () => {
  const router = useRouter();
  return (
    <View className="flex-1 bg-background">
      <EmptyState
        icon={CircleQuestionMark}
        title="This page doesn't exist"
        message="The link may be from a newer version of Nexul, or the page moved."
        action={
          <Button onPress={() => router.replace("/inbox")}>
            <Text>Go to Inbox</Text>
          </Button>
        }
      />
    </View>
  );
};
