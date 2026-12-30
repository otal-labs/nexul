import { TextClassContext } from '@/components/ui/text';
import { cn } from '@/lib/utils';
import { cva, type VariantProps } from 'class-variance-authority';
import { Platform, Pressable, type View } from 'react-native';
import Animated, { useAnimatedStyle, useSharedValue, withTiming } from 'react-native-reanimated';

import { haptics } from '@/lib/haptics';
import { ease, useReducedMotion } from '@/lib/motion';

const buttonVariants = cva('group shrink-0 flex-row items-center justify-center gap-2 rounded-full', {
  variants: {
    variant: {
      default: 'bg-brand active:bg-brand/85',
      destructive: 'bg-destructive-fill active:bg-destructive-fill/85',
      outline: 'bg-secondary active:bg-secondary/70',
      ghost: 'active:bg-accent',
    },
    size: {
      default: 'min-h-12.5 px-6 py-2',
      sm: 'min-h-10 gap-1.5 px-4 py-1.5',
      lg: 'min-h-14 px-7 py-2',
    },
  },
  defaultVariants: {
    variant: 'default',
    size: 'default',
  },
});

const buttonTextVariants = cva('text-foreground text-body font-semibold', {
  variants: {
    variant: {
      default: 'text-brand-foreground',
      destructive: 'text-white',
      outline: 'group-active:text-accent-foreground',
      ghost: 'group-active:text-accent-foreground',
    },
    size: {
      default: '',
      sm: 'text-label',
      lg: '',
    },
  },
  defaultVariants: {
    variant: 'default',
    size: 'default',
  },
});

// A disabled button keeps its shape in the neutral fill and takes muted ink; never a lower opacity.
const disabledFill: Record<NonNullable<VariantProps<typeof buttonVariants>['variant']>, string> = {
  default: 'bg-card active:bg-card',
  destructive: 'bg-card active:bg-card',
  outline: 'bg-card active:bg-card',
  ghost: '',
};

type ButtonProps = Omit<React.ComponentProps<typeof Pressable>, 'ref'> &
  VariantProps<typeof buttonVariants> & { ref?: React.Ref<View> };

const AnimatedPressable = Animated.createAnimatedComponent(Pressable);

// A labelled button presses to 0.97 on the finger's touch and lets go over 150ms, as on the web; never under reduced motion.
// A destructive press is the confirm itself, so it warns in the hand as well as in red.
function Button({ className, variant, size, onPress, onPressIn, onPressOut, disabled, ...props }: ButtonProps) {
  // A busy button blocks presses but keeps its fill and text: grey would read as not allowed.
  const busy = props['aria-busy'] === true;
  const greyed = !!disabled && !busy;
  const reduced = useReducedMotion();
  const pressed = useSharedValue(1);
  const style = useAnimatedStyle(() => ({ transform: [{ scale: pressed.get() }] }));
  return (
    <TextClassContext.Provider value={cn(buttonTextVariants({ variant, size }), greyed && 'text-muted-foreground')}>
      <AnimatedPressable
        className={cn(buttonVariants({ variant, size }), className, greyed && disabledFill[variant ?? 'default'])}
        role="button"
        style={style}
        onPressIn={(e) => {
          if (!reduced) pressed.set(withTiming(0.97, { duration: 100, easing: ease.out }));
          onPressIn?.(e);
        }}
        onPressOut={(e) => {
          pressed.set(withTiming(1, { duration: 150, easing: ease.out }));
          onPressOut?.(e);
        }}
        onPress={(e) => {
          if (variant === 'destructive') haptics.warning();
          onPress?.(e);
        }}
        {...props}
        // Android keeps a view's enabled state when the key goes missing, and swaps an unlabelled view's name for "busy" for good.
        aria-busy={Platform.OS !== 'android' && busy}
        aria-disabled={!!disabled || busy || !!props['aria-disabled']}
        disabled={disabled || busy || undefined}
      />
    </TextClassContext.Provider>
  );
}

export { Button };
export type { ButtonProps };
