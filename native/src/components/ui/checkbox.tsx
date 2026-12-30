import { CheckBold } from '@/components/ui/glyphs';
import { Icon } from '@/components/ui/icon';
import { cn } from '@/lib/utils';
import * as CheckboxPrimitive from '@rn-primitives/checkbox';

const DEFAULT_HIT_SLOP = 24;

function Checkbox({ className, ...props }: React.ComponentProps<typeof CheckboxPrimitive.Root>) {
  return (
    <CheckboxPrimitive.Root
      className={cn(
        'border-input size-[22px] shrink-0 overflow-hidden rounded-[7px] border-[1.5px]',
        props.checked && 'border-brand',
        props.disabled && 'opacity-50',
        className
      )}
      hitSlop={DEFAULT_HIT_SLOP}
      {...props}>
      <CheckboxPrimitive.Indicator className="bg-brand h-full w-full items-center justify-center">
        <Icon as={CheckBold} size={15} className="text-brand-foreground" />
      </CheckboxPrimitive.Indicator>
    </CheckboxPrimitive.Root>
  );
}

export { Checkbox };
