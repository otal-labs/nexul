import { useRouter } from "expo-router";

import { EmptyState } from "@/components/EmptyState";
import { Button } from "@/components/ui/button";
import { FolderLock } from "@/components/ui/glyphs";
import { Text } from "@/components/ui/text";

// What a screen shows once its project was taken away while it was open (ADR 0148).
export const ProjectRevokedState = () => {
  const router = useRouter();
  return (
    <EmptyState
      icon={FolderLock}
      title="You no longer have access to this project"
      message="Someone changed your access. Projects you can still open are in the project picker."
      action={
        <Button onPress={() => router.navigate("/inbox")}>
          <Text>Go to Inbox</Text>
        </Button>
      }
    />
  );
};
