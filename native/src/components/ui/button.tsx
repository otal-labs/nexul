import { TextClassContext } from '@/components/ui/text';
import { cn } from '@/lib/utils';
import { cva, type VariantProps } from 'class-variance-authority';
import { Platform, Pressable, type View } from 'react-native';
import Animated, { useAnimatedStyle, useSharedValue, withTiming } from 'react-native-reanimated';

import { haptics } from '@/lib/haptics';
import { ease, useReducedMotion } from '@/lib/motion';

const buttonVariants = cva(
  cn(
    'group shrink-0 flex-row items-center justify-center gap-2 rounded-md shadow-none',
    Platform.select({
      web: "focus-visible:border-ring focus-visible:ring-ring/50 aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 aria-invalid:border-destructive whitespace-nowrap outline-none transition-all focus-visible:ring-[3px] disabled:pointer-events-none [&_svg:not([class*='size-'])]:size-4 [&_svg]:pointer-events-none [&_svg]:shrink-0",
    })
  ),
  {
    variants: {
      variant: {
        default: cn(
          'bg-brand active:bg-brand/85',
          Platform.select({ web: 'hover:bg-brand/90' })
        ),
        destructive: cn(
          'bg-destructive-fill active:bg-destructive-fill/85',
          Platform.select({
            web: 'hover:bg-destructive/90 focus-visible:ring-destructive/20 dark:focus-visible:ring-destructive/40',
          })
        ),
        outline: cn(
          'border-input bg-card/60 active:bg-accent border',
          Platform.select({
            web: 'hover:bg-accent dark:hover:bg-input/50',
          })
        ),
        secondary: cn(
          'bg-secondary active:bg-secondary/80',
          Platform.select({ web: 'hover:bg-secondary/80' })
        ),
        ghost: cn(
          'active:bg-accent',
          Platform.select({ web: 'hover:bg-accent dark:hover:bg-accent/50' })
        ),
        link: '',
      },
      size: {
        default: cn('min-h-12 px-5 py-2', Platform.select({ web: 'has-[>svg]:px-3' })),
        sm: cn('min-h-11 gap-1.5 rounded-md px-3 py-2', Platform.select({ web: 'has-[>svg]:px-2.5' })),
        lg: cn('min-h-12 rounded-md px-6 py-2', Platform.select({ web: 'has-[>svg]:px-4' })),
        icon: 'h-11 w-11',
      },
    },
    defaultVariants: {
      variant: 'default',
      size: 'default',
    },
  }
);

const buttonTextVariants = cva(
  cn(
    'text-foreground text-body font-medium',
    Platform.select({ web: 'pointer-events-none transition-colors' })
  ),
  {
    variants: {
      variant: {
        default: 'text-brand-foreground font-semibold',
        destructive: 'text-white font-semibold',
        outline: cn(
          'group-active:text-accent-foreground',
          Platform.select({ web: 'group-hover:text-accent-foreground' })
        ),
        secondary: 'text-secondary-foreground',
        ghost: 'group-active:text-accent-foreground',
        link: cn(
          'text-primary group-active:underline',
          Platform.select({ web: 'underline-offset-4 hover:underline group-hover:underline' })
        ),
      },
      size: {
        default: '',
        sm: '',
        lg: '',
        icon: '',
      },
    },
    defaultVariants: {
      variant: 'default',
      size: 'default',
    },
  }
);

// A disabled button loses its fill, a filled one keeping its shape as a hairline, and takes muted ink; never a lower opacity.
const disabledFill: Record<NonNullable<VariantProps<typeof buttonVariants>['variant']>, string> = {
  default: 'border border-border bg-transparent active:bg-transparent',
  destructive: 'border border-border bg-transparent active:bg-transparent',
  secondary: 'border border-border bg-transparent active:bg-transparent',
  outline: 'bg-transparent active:bg-transparent',
  ghost: '',
  link: '',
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

export { Button, buttonTextVariants, buttonVariants };
export type { ButtonProps };
