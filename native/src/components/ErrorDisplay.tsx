import { View } from "react-native";

import { errorMessage, isNotFound } from "@/api/errors";
import { CircleAlert } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

interface ErrorDisplayProps {
  error: unknown;
  // A detail screen passes what its 404 means; the raw server message is for every other failure.
  notFound?: string;
  className?: string;
}

export const ErrorDisplay = ({ error, notFound, className }: ErrorDisplayProps) => {
  const missing = notFound !== undefined && isNotFound(error);
  return (
    <View accessible role="alert" className={cn("flex-row items-start gap-2.5 px-5 py-2", className)}>
      {!missing && <Icon as={CircleAlert} className="mt-0.5 size-[18px] text-destructive" />}
      <Text className={cn("flex-1 text-label", missing ? "text-muted-foreground" : "text-foreground")}>
        {missing ? notFound : errorMessage(error)}
      </Text>
    </View>
  );
};
