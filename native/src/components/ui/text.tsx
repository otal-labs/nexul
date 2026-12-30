import { cn } from '@/lib/utils';
import * as React from 'react';
import { Text as RNText, type TextProps } from 'react-native';

const TextClassContext = React.createContext<string | undefined>(undefined);

function Text({ className, ...props }: TextProps) {
  const textClass = React.useContext(TextClassContext);
  return <RNText className={cn('text-foreground font-sans text-base', textClass, className)} {...props} />;
}

export { Text, TextClassContext };
