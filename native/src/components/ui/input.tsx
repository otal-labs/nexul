import { cn } from '@/lib/utils';
import { TextInput } from 'react-native';

function Input({
  className,
  ...props
}: React.ComponentProps<typeof TextInput> & React.RefAttributes<TextInput>) {
  return (
    <TextInput
      className={cn(
        'bg-secondary font-sans text-foreground flex h-[50px] w-full min-w-0 flex-row items-center rounded-lg px-4 py-1 text-body',
        props.editable === false && 'opacity-50',
        className
      )}
      placeholderTextColorClassName="accent-muted-foreground"
      cursorColorClassName="accent-brand"
      selectionColorClassName="accent-brand/40"
      {...props}
    />
  );
}

export { Input };
