import { cn } from '@/lib/utils';
import { textMax } from '@nexul/client-core/textLimits';
import { TextInput } from 'react-native';

function Textarea({
  className,
  ...props
}: React.ComponentProps<typeof TextInput> & React.RefAttributes<TextInput>) {
  return (
    <TextInput
      className={cn(
        'font-sans text-foreground bg-secondary flex min-h-24 w-full flex-row rounded-lg px-4 py-3 text-body',
        props.editable === false && 'opacity-50',
        className
      )}
      placeholderTextColorClassName="accent-muted-foreground"
      cursorColorClassName="accent-brand"
      selectionColorClassName="accent-brand/40"
      maxLength={textMax}
      multiline
      numberOfLines={8}
      textAlignVertical="top"
      {...props}
    />
  );
}

export { Textarea };
